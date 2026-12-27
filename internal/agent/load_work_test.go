package agent

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/peerupdate"
)

// A workload is prepared outside the timed path and starts on the first
// active input. A completed cycle counts only when all its checks pass.
type loadJob struct {
	name  string
	pause time.Duration
	cycle func(int) error
	runs  int
	err   error
}
type loadWork struct {
	pacing *loadPacing
	begin  chan struct{}
	cancel context.CancelFunc
	jobs   []*loadJob
	group  sync.WaitGroup
}

func newLoadWork(t *testing.T, role string) *loadWork {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	w := &loadWork{begin: make(chan struct{}), cancel: cancel}
	scenario := os.Getenv("KRASIS_LOAD_CASE")
	if scenario == "idle" || scenario == "interrupt" || scenario == "receiver-stall" || scenario == "receiver-stall-clicks" {
		return w
	}
	target, profile, _ := strings.Cut(scenario, "-")
	if target != "sender" && target != "receiver" {
		t.Fatal("invalid load target")
	}
	if target != role {
		return w
	}
	add := func(name string, pause time.Duration, task func(int) error) {
		w.jobs = append(w.jobs, &loadJob{name: name, pause: pause, cycle: task})
	}
	probe := profile == "paced" || profile == "stepped"
	mixed := profile == "mixed" || profile == "mixed-no-transfer" || probe
	if probe {
		w.pacing = &loadPacing{stepped: profile == "stepped"}
		add("transfer", 100*time.Millisecond, transferLoad(t, w.pacing))
	}
	if profile == "build" || mixed {
		add("build", 0, buildLoad(t))
		for i := range 2 {
			add(fmt.Sprintf("cpu%d", i), 0, cpuLoad)
		}
	}
	if profile == "memory" || mixed || profile == "combined" {
		add("memory", 25*time.Millisecond, memoryLoad())
	}
	if profile == "files" || mixed || profile == "combined" {
		add("files", 50*time.Millisecond, filesLoad(t.TempDir()))
	}
	if profile == "background" {
		add("clipboard", 100*time.Millisecond, largeClipboardLoad(t))
	}
	if profile == "combined" || profile == "transfer" || profile == "mixed" || profile == "background" {
		add("transfer", 100*time.Millisecond, transferLoad(t, nil))
	}
	if len(w.jobs) == 0 {
		t.Fatal("invalid load profile")
	}
	for _, job := range w.jobs {
		w.group.Go(func() {
			select {
			case <-ctx.Done():
				return
			case <-w.begin:
			}
			for ctx.Err() == nil {
				job.err = job.cycle(job.runs)
				if job.err != nil {
					return
				}
				job.runs++
				if job.pause > 0 {
					select {
					case <-ctx.Done():
						return
					case <-time.After(job.pause):
					}
				}
			}
		})
	}
	return w
}
func (w *loadWork) start() { close(w.begin) }
func (w *loadWork) stop(t *testing.T) map[string]int {
	t.Helper()
	w.cancel()
	w.group.Wait()
	counts := make(map[string]int)
	for _, j := range w.jobs {
		if j.err != nil || j.runs == 0 {
			t.Fatalf("workload %s completed %d cycles: %v", j.name, j.runs, j.err)
		}
		counts[j.name] = j.runs
	}
	if w.pacing != nil {
		counts["paced_slices"] = w.pacing.delayed
	}
	return counts
}

// Trial only. Queue callbacks run under the FIFO lock. The transfer worker
// reads the deadline between 128 KiB slices and owns its slice counters.
type loadPacing struct {
	stepped         bool
	until           atomic.Int64
	first, last     time.Time
	slices, delayed int
}

func (p *loadPacing) observe(now time.Time, severe bool) {
	gap := now.Sub(p.last)
	if gap > 300*time.Millisecond {
		p.first = now
	}
	if severe {
		p.until.Store(now.Add(2 * time.Second).UnixNano())
	}
	if gap < 50*time.Millisecond {
		return
	}
	p.last = now
	if !p.stepped || p.first.Equal(now) {
		return
	}
	hold := 600 * time.Millisecond
	if now.Sub(p.first) >= 300*time.Millisecond {
		hold = time.Second
	}
	if next := now.Add(hold).UnixNano(); next > p.until.Load() {
		p.until.Store(next)
	}
}
func (p *loadPacing) yield() bool {
	remaining := time.Duration(p.until.Load() - time.Now().UnixNano())
	if remaining <= 0 {
		return false
	}
	p.slices++
	if p.stepped && remaining <= 600*time.Millisecond {
		stride := 2
		if remaining <= 300*time.Millisecond {
			stride = 4
		}
		if p.slices%stride != 0 {
			return false
		}
	}
	p.delayed++
	return true
}

func cpuLoad(int) error {
	var data [8192]byte
	for range 128 {
		sum := sha256.Sum256(data[:])
		copy(data[:], sum[:])
	}
	runtime.KeepAlive(&data)
	return nil
}

// Force both packages through compilation using a changing source file.
// Keep the fixture offline and independent of the user's module and workspace.
func buildLoad(t *testing.T) func(int) error {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module fixture.local/load\n\ngo 1.26\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dirs := []string{filepath.Join(root, "first"), filepath.Join(root, "second")}
	for _, dir := range dirs {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte("package calc\nimport \"testing\"\nfunc TestCalc(t *testing.T){if Value()<0{t.Fatal()}}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return func(n int) error {
		for _, dir := range dirs {
			if err := os.WriteFile(filepath.Join(dir, "calc.go"), fmt.Appendf(nil, "package calc\nfunc Value() int{return %d}", n), 0600); err != nil {
				return err
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "-p", "2", "./...")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local", "GOFLAGS=")
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("fixture tests: %w %s", err, output)
		}
		return nil
	}
}

func memoryLoad() func(int) error {
	var live [8][]byte
	return func(n int) error {
		b := make([]byte, 8<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = byte(n + 1)
		}
		live[n%len(live)] = b
		if n%4 == 0 {
			runtime.GC()
		}
		runtime.KeepAlive(live)
		return nil
	}
}

func filesLoad(dir string) func(int) error {
	block := bytes.Repeat([]byte("generated source\n"), 512)
	return func(int) error {
		for i := range 64 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("source-%d", i)), block, 0600); err != nil {
				return err
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !bytes.Contains(data, []byte("source")) {
				return fmt.Errorf("missing fixture text")
			}
			if err := os.Remove(path); err != nil {
				return err
			}
		}
		return nil
	}
}

// Exercise clipboard file validation and a concurrent TLS file copy. No
// access to the OS clipboard, pairing database or product download folder.
func transferLoad(t testing.TB, pacing *loadPacing) func(int) error {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	file, err := z.CreateHeader(&zip.FileHeader{Name: "generated.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(make([]byte, 2<<20)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(buf.Bytes()) }))
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = 5 * time.Second
	path := filepath.Join(t.TempDir(), "copy.zip")
	return func(int) error {
		res, err := client.Get(server.URL)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		var reader io.Reader = res.Body
		if pacing != nil {
			manager := &peerupdate.Manager{YieldFileTraffic: pacing.yield}
			api, ok := any(manager).(interface {
				PacedClipboardReader(context.Context, io.Reader, int) io.Reader
			})
			if !ok {
				return fmt.Errorf("baseline has no paced reader")
			}
			reader = api.PacedClipboardReader(t.Context(), reader, buf.Len())
		}
		data, err := io.ReadAll(io.LimitReader(reader, int64(buf.Len()+1)))
		if err != nil {
			return err
		}
		if !bytes.Equal(data, buf.Bytes()) || !peerupdate.ValidClipboardPayload("files", data) {
			return fmt.Errorf("invalid clipboard copy")
		}
		return os.WriteFile(path, data, 0600)
	}
}

// Run independently of the TLS file copy. Old comparison trees consume the
// same fixture without the new per-slice pressure checks.
func largeClipboardLoad(t *testing.T) func(int) error {
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	f, err := z.CreateHeader(&zip.FileHeader{Name: "large.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(make([]byte, 16<<20)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	m := &peerupdate.Manager{}
	data := make([]byte, archive.Len())
	return func(i int) error {
		var src io.Reader = bytes.NewReader(archive.Bytes())
		if paced, ok := any(m).(interface {
			PacedClipboardReader(context.Context, io.Reader, int) io.Reader
		}); ok {
			// Alternate busy and recovered transfers.
			m.YieldFileTraffic = func() bool { return i%2 == 0 }
			src = paced.PacedClipboardReader(t.Context(), src, len(data))
		}
		if _, err := io.ReadFull(src, data); err != nil {
			return err
		}
		if !bytes.Equal(data, archive.Bytes()) || !peerupdate.ValidClipboardPayload("files", data) {
			return fmt.Errorf("invalid large clipboard copy")
		}
		return nil
	}
}

// No concurrent input or artificial inter-copy sleep. Count verified payload only.
func BenchmarkIdleTransfer(b *testing.B) {
	copyFile := transferLoad(b, &loadPacing{})
	b.SetBytes(2 << 20)
	for b.Loop() {
		if err := copyFile(0); err != nil {
			b.Fatal(err)
		}
	}
}
