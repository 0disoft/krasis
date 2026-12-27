package agent

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
)

var configureLoadTLS func(*tls.Config)

// Opt-in loopback run. The receiver is the test parent. Only the sender
// subprocess produces input. Neither endpoint installs a native hook.
type loadEndpoint struct {
	QueuePeak                  int
	Clicks                     []int64
	WaitP99                    int64
	WaitCount                  int
	Pressure                   bool
	Deadline                   bool
	LateUS                     int64
	Cycles                     map[string]int
	Times                      []int64
	Pulses, Received           int
	TickMaxUS                  int64
	TickP99, GateP99, WriteP99 int64
	Ticks                      int
	Clean                      bool
	Fault                      string
}

type loadMeter struct {
	pacing         *loadPacing
	peak           int
	sent, received atomic.Int64
	// The single pulse worker writes these until RunSession joins it.
	ticks, gate, write []int64
	waits              []int64 // FIFO observer, read only after RunSession returns.
	start, work        time.Time
}

func (m *loadMeter) ObserveInputQueueDepth(depth int) {
	m.peak = max(m.peak, depth)
	if depth >= 16 && m.pacing != nil {
		m.pacing.observe(time.Now(), true)
	}
}
func (m *loadMeter) ObserveInputQueueWait(d time.Duration) {
	m.waits = append(m.waits, d.Microseconds())
	if m.pacing != nil && d >= 8*time.Millisecond {
		m.pacing.observe(time.Now(), d >= 30*time.Millisecond)
	}
}

func (m *loadMeter) ObserveHeartbeatSent(string, time.Time)     { m.sent.Add(1) }
func (m *loadMeter) ObserveHeartbeatReceived(string, time.Time) { m.received.Add(1) }
func (m *loadMeter) ObserveTimerLateness(d time.Duration) {
	m.ticks = append(m.ticks, d.Microseconds())
}

func (m *loadMeter) ObserveHeartbeatSend(stage peer.HeartbeatStage, at time.Time) {
	switch stage {
	case peer.HeartbeatStart:
		m.start = at
		m.work = time.Time{}
	case peer.HeartbeatGate:
		m.gate = append(m.gate, at.Sub(m.start).Microseconds())
	case peer.HeartbeatWork:
		m.work = at
	case peer.HeartbeatComplete, peer.HeartbeatFailed:
		if !m.work.IsZero() {
			m.write = append(m.write, at.Sub(m.work).Microseconds())
		}
	}
}

type loadSource struct {
	*loadEndpoint
	batches int
	start   func()
}

func (s *loadSource) RunWithBoundary(ctx context.Context, session *wininput.SourceSession, b wininput.BoundaryObserver, ready func()) error {
	if ready != nil {
		ready()
	}
	move := control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}
	if err := b.Observe(move, 99); err != nil {
		return err
	}
	for !session.Active() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
	s.start()
	clicks := loadClicks(1) > 0
	start := time.Now()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for i := 1; i <= s.batches; i++ {
		due := start.Add(time.Duration(i) * 10 * time.Millisecond)
		timer.Reset(time.Until(due))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			s.LateUS = max(s.LateUS, time.Since(due).Microseconds())
		}
		for range 5 {
			at := time.Now().UnixNano()
			if !session.Offer(move) {
				return errors.New("load move rejected")
			}
			s.Times = append(s.Times, at)
		}
		if clicks && i%10 == 0 {
			s.Clicks = append(s.Clicks, time.Now().UnixNano())
			for _, kind := range []control.InputActionKind{control.InputButtonDown, control.InputButtonUp} {
				if !session.Offer(control.InputAction{Kind: kind, Code: 1}) {
					return errors.New("load click rejected")
				}
			}
		}
		if i%5 == 0 {
			for _, kind := range []control.InputActionKind{control.InputKeyDown, control.InputKeyUp} {
				if !session.Offer(control.InputAction{Kind: kind, Code: uint32(30 + (i/5-1)%8)}) {
					return errors.New("load key rejected")
				}
			}
		}
	}
	// A final move proves the last key-up reached dispatch before cleanup.
	at := time.Now().UnixNano()
	if !session.Offer(move) {
		return errors.New("load end marker rejected")
	}
	s.Times = append(s.Times, at)
	<-ctx.Done()
	return ctx.Err()
}

type loadReceiver struct {
	stall      time.Duration
	resumed    int64
	dispatches []int64
	button     bool
	*testInput
	report               *loadEndpoint
	target, stopAt, keys int
	down, bad            bool
	start                func()
	complete             chan struct{}
}

func (r *loadReceiver) Move(ctx context.Context, x, y int32) error {
	if len(r.report.Times) == 0 {
		r.start()
	}
	if r.stall > 0 && len(r.report.Times) >= 25 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.stall):
		}
		r.resumed = time.Now().UnixNano()
		r.stall = 0
	}
	if r.down || r.button || x <= 0 || y != 0 || len(r.report.Times)+int(x) > r.target {
		r.bad = true
		return errors.New("unexpected pointer displacement")
	}
	// A coalesced run has one native dispatch timestamp for all unit moves.
	now := time.Now().UnixNano()
	r.dispatches = append(r.dispatches, now)
	for range x {
		r.report.Times = append(r.report.Times, now)
	}
	if len(r.report.Times)-int(x) < r.stopAt && len(r.report.Times) >= r.stopAt {
		close(r.complete)
	}
	return nil
}
func (r *loadReceiver) Press(_ context.Context, k control.PressedToken) error {
	if k.Kind == control.PressedMouseButton {
		if r.down || r.button || k.Code != 1 || len(r.report.Times) != (len(r.report.Clicks)+1)*50 {
			r.bad = true
		}
		r.report.Clicks = append(r.report.Clicks, time.Now().UnixNano())
		r.button = true
		return nil
	}
	if r.button || r.down || k.Code != uint32(30+r.keys%8) || len(r.report.Times) != (r.keys+1)*25 {
		r.bad = true
	}
	r.down = true
	return nil
}
func (r *loadReceiver) Release(_ context.Context, k control.PressedToken) error {
	if k.Kind == control.PressedMouseButton {
		if !r.button || k.Code != 1 {
			r.bad = true
		}
		r.button = false
		return nil
	}
	if r.button || !r.down || k.Code != uint32(30+r.keys%8) || len(r.report.Times) != (r.keys+1)*25 {
		r.bad = true
	}
	r.down = false
	r.keys++
	return nil
}

func runLoadEndpoint(t *testing.T, ctx context.Context, c *tls.Conn, role string, seconds int, report *loadEndpoint) *loadReceiver {
	t.Helper()
	conn, err := transport.NewPeerConnection(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	work := newLoadWork(t, role)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds*2+5)*time.Second)
	defer cancel()
	capacity := 4 * (seconds*2 + 6)
	meter := &loadMeter{pacing: work.pacing, ticks: make([]int64, 0, capacity), gate: make([]int64, 0, capacity), write: make([]int64, 0, capacity)}
	cfg := DefaultConfig(control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 10})
	cfg.Liveness = &LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
	cfg.LivenessObserver = meter
	deps := Dependencies{Connection: conn, Hook: &idleHook{}, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{}}
	var input *loadReceiver
	if role == "sender" {
		deps.Hook = &loadSource{report, seconds * 100, work.start}
	} else {
		input = &loadReceiver{testInput: newTestInput(false), target: seconds*500 + 1, report: report, start: work.start, complete: make(chan struct{})}
		input.stopAt = input.target
		if scenario := os.Getenv("KRASIS_LOAD_CASE"); scenario == "receiver-stall" || scenario == "receiver-stall-clicks" {
			input.stall = 1350 * time.Millisecond
		}
		if os.Getenv("KRASIS_LOAD_CASE") == "interrupt" {
			input.stopAt = 100
		}
		deps.Input = input
		go func() {
			select {
			case <-input.complete:
				if input.stopAt < input.target {
					_ = conn.Close()
				} else {
					cancel()
				}
			case <-ctx.Done():
			}
		}()
	}
	result, err := RunSession(ctx, cfg, deps)
	report.Deadline = errors.Is(ctx.Err(), context.DeadlineExceeded)
	report.Clean = result.Recovery.Verified()
	report.Pulses, report.Received = int(meter.sent.Load()), int(meter.received.Load())
	slices.Sort(meter.ticks)
	slices.Sort(meter.gate)
	slices.Sort(meter.write)
	report.Ticks = len(meter.ticks)
	report.QueuePeak = meter.peak
	slices.Sort(meter.waits)
	report.WaitCount = len(meter.waits)
	report.WaitP99 = loadPercentile(meter.waits, 99)
	if cap, ok := any(conn).(interface{ SupportsInputPressure() bool }); ok {
		report.Pressure = cap.SupportsInputPressure()
	}
	report.TickMaxUS = loadPercentile(meter.ticks, 100)
	report.TickP99 = loadPercentile(meter.ticks, 99)
	report.GateP99 = loadPercentile(meter.gate, 99)
	report.WriteP99 = loadPercentile(meter.write, 99)
	if err != nil {
		report.Fault = DescribeSessionFailure(err).Code
	}
	report.Cycles = work.stop(t)
	return input
}

// Preserve the original stall trace so its recovery remains comparable.
func loadClicks(seconds int) int {
	if os.Getenv("KRASIS_LOAD_CASE") == "receiver-stall" {
		return 0
	}
	return seconds * 10
}

func loadSeconds(t *testing.T) int {
	n, err := strconv.Atoi(os.Getenv("KRASIS_LOAD_SECONDS"))
	if err != nil || n < 1 || n > 60 {
		t.Fatal("load duration must be 1..60 seconds")
	}
	return n
}

func TestLoadSenderChild(t *testing.T) {
	dir := os.Getenv("KRASIS_LOAD_CHILD")
	if dir == "" {
		t.Skip("loopback sender subprocess only")
	}
	addr, err := net.ResolveTCPAddr("tcp4", os.Getenv("KRASIS_LOAD_ADDRESS"))
	if err != nil || !addr.IP.IsLoopback() {
		t.Fatal("loopback required")
	}
	client, err := transport.NewClientTLSConfig(loadAgentIdentity(t, filepath.Join(dir, "connector")), loadAgentRoots(t, filepath.Join(dir, "connector", "ca.pem")), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if configureLoadTLS != nil {
		configureLoadTLS(client)
	}
	raw, err := net.DialTimeout("tcp4", addr.String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var s loadEndpoint
	runLoadEndpoint(t, t.Context(), tls.Client(raw, client), "sender", loadSeconds(t), &s)
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("SENDER %s\n", data)
}

func loadPercentile(sorted []int64, p int) int64 {
	if len(sorted) == 0 {
		return -1
	}
	return sorted[(len(sorted)*p+99)/100-1]
}

func TestLoadLoopback(t *testing.T) {
	if os.Getenv("KRASIS_LOAD_CASE") == "" {
		t.Skip("run scripts/test-load.py")
	}
	measureLoad(t)
}

// Negative control: closing the socket before delivery must not look like
// the planned shutdown after the last move.
func TestLoadDetectsInterruption(t *testing.T) {
	t.Setenv("KRASIS_LOAD_CASE", "interrupt")
	t.Setenv("KRASIS_LOAD_SECONDS", "1")
	if got := measureLoad(t); got != 1 {
		t.Fatal("missed early disconnect", got)
	}
}

func measureLoad(t *testing.T) int {
	scenario := os.Getenv("KRASIS_LOAD_CASE")

	seconds := loadSeconds(t)
	dir := filepath.Join(t.TempDir(), "identity")
	if _, err := peercredentials.Generate(dir, "127.0.0.1", time.Now()); err != nil {
		t.Fatal(err)
	}
	server, err := transport.NewServerTLSConfig(loadAgentIdentity(t, filepath.Join(dir, "listener")), loadAgentRoots(t, filepath.Join(dir, "listener", "ca.pem")))
	if err != nil {
		t.Fatal(err)
	}
	if configureLoadTLS != nil {
		configureLoadTLS(server)
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(2*seconds+20)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestLoadSenderChild$")
	cmd.Env = append(os.Environ(), "KRASIS_LOAD_CHILD="+dir, "KRASIS_LOAD_ADDRESS="+listener.Addr().String())
	var output strings.Builder
	cmd.Stdout = &output
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	raw, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var sender, receiver loadEndpoint
	input := runLoadEndpoint(t, ctx, tls.Server(raw, server), "receiver", seconds, &receiver)
	if err := cmd.Wait(); err != nil {
		t.Fatal(err, output.String())
	}
	_, line, ok := strings.Cut(output.String(), "SENDER ")
	line, _, _ = strings.Cut(line, "\n")
	if !ok || json.Unmarshal([]byte(line), &sender) != nil {
		t.Fatal("missing sender measurements")
	}
	if len(receiver.Times) > len(sender.Times) {
		t.Fatal("duplicate moves")
	}
	var intervals, clicks []int64
	for i := 1; i < len(input.dispatches); i++ {
		if input.dispatches[i] < input.dispatches[i-1] {
			t.Fatal("dispatch clock moved backwards")
		}
		intervals = append(intervals, (input.dispatches[i]-input.dispatches[i-1])/1000)
	}
	if len(receiver.Clicks) > len(sender.Clicks) {
		t.Fatal("duplicate clicks")
	}
	for i, at := range receiver.Clicks {
		if at < sender.Clicks[i] {
			t.Fatal("click clock moved backwards")
		}
		clicks = append(clicks, (at-sender.Clicks[i])/1000)
	}
	slices.Sort(intervals)
	slices.Sort(clicks)
	// First applied move offered after the injected stall ended.
	var recovery *int64
	var latencies []int64
	for i, at := range receiver.Times {
		if input.resumed != 0 && recovery == nil && sender.Times[i] >= input.resumed {
			us := (at - input.resumed) / 1000
			recovery = &us
		}
		delta := at - sender.Times[i]
		if delta < 0 {
			t.Fatal("host clock moved backwards")
		}
		latencies = append(latencies, delta/1000)
	}
	slices.Sort(latencies)
	disconnects := 0
	if sender.Deadline || receiver.Deadline {
		t.Fatal("harness deadline reached before session completed")
	}
	if len(latencies) != input.target {
		disconnects = 1
	}
	// Only early terminations count. EOF after the final marker is planned.
	row := map[string]any{
		"case": scenario, "seconds": seconds, "disconnects": disconnects,
		"sent": len(sender.Times), "delivered": len(latencies), "key_pairs": input.keys,
		"p50_us":                 loadPercentile(latencies, 50),
		"p95_us":                 loadPercentile(latencies, 95),
		"p99_us":                 loadPercentile(latencies, 99),
		"sender_schedule_max_us": sender.LateUS,
		"missing_moves":          input.target - len(latencies),
		"missing_clicks":         loadClicks(seconds) - len(clicks),
		"missing_key_pairs":      seconds*20 - input.keys,
		"dispatch_count":         len(input.dispatches),
		"interval_p99_us":        loadPercentile(intervals, 99),
		"click_count":            len(clicks),
		"click_p99_us":           loadPercentile(clicks, 99),
		"queue_count":            receiver.WaitCount,
		"queue_p99_us":           receiver.WaitP99,
		"recovery_us":            recovery,
	}
	for role, endpoint := range map[string]loadEndpoint{"sender": sender, "receiver": receiver} {
		if endpoint.Pressure != (configureLoadTLS != nil) {
			t.Fatal("unexpected pressure negotiation", role)
		}
		row[role+"_pressure_capable"] = endpoint.Pressure
		row[role+"_queue_peak"] = endpoint.QueuePeak
		row[role+"_cycles"] = endpoint.Cycles
		row[role+"_heartbeats"] = endpoint.Pulses
		row[role+"_received"] = endpoint.Received
		row[role+"_tick_max_us"] = endpoint.TickMaxUS
		row[role+"_ticks"] = endpoint.Ticks
		row[role+"_tick_p99_us"] = endpoint.TickP99
		row[role+"_gate_p99_us"] = endpoint.GateP99
		row[role+"_write_p99_us"] = endpoint.WriteP99
	}
	if disconnects != 0 {
		row["sender_fault"] = sender.Fault
		row["receiver_fault"] = receiver.Fault
	}
	data, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("KRASIS_LOAD %s\n", data)
	if len(latencies) == 0 || input.bad || input.down || input.button || !sender.Clean || !receiver.Clean || disconnects == 0 && (len(clicks) != loadClicks(seconds) || input.keys != seconds*20 || sender.Pulses == 0 || receiver.Pulses == 0) {
		t.Fatalf("invalid run: moves=%d keys=%d bad=%t clean=%t/%t faults=%s/%s", len(latencies), input.keys, input.bad, sender.Clean, receiver.Clean, sender.Fault, receiver.Fault)
	}
	return disconnects
}
