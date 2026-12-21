//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/peerupdate"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type fileWire struct {
	net.Conn
	bytes       int
	loseReceipt string
}

func (w *fileWire) Write(b []byte) (int, error) {
	if w.loseReceipt != "" {
		if _, err := os.Stat(w.loseReceipt); err == nil {
			w.Conn.Close()
			return 0, net.ErrClosed
		}
	}
	n, err := w.Conn.Write(b)
	w.bytes += n
	return n, err
}

func TestWorkspaceFileResume(t *testing.T) {
	for _, mode := range []string{"replacement", "unchanged", "receipt", "collision", "tamper"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			a, b := pairNodes(t, ctx)
			runPair(t, ctx, a, b, "clean")
			old := pairState(t, a).Document
			data := bytes.Repeat([]byte("file-payload"), 200000)
			sum := sha256.Sum256(data)
			tx := peerupdate.WorkspaceFile{Name: "sample.bin", Until: time.Now().UTC().Add(5 * time.Minute)}
			rx := tx
			rx.Downloads = t.TempDir()
			dir := filepath.Join(rx.Downloads, peerupdate.ReceivedDirectory)
			final := filepath.Join(dir, rx.Name)
			offer := PairTransfer{ID: v1.SeedID("offer", mode), Format: "file", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
			part := filepath.Join(dir, ".krasis-v1-part-"+offer.ID)
			transfer := func(stopAt int64, lose, success bool) (int, []int64) {
				t.Helper()
				s, r := a, b
				left, right := net.Pipe()
				out, in := &fileWire{Conn: left}, &fileWire{Conn: right}
				if lose {
					in.loseReceipt = final
				}
				send, receive := offer, offer
				send.File, receive.File = &tx, &rx
				if !tx.Restore {
					send.Source = bytes.NewReader(data)
				}
				var progress []int64
				receive.Verified = func(n int64) {
					progress = append(progress, n)
					if n == stopAt {
						right.Close()
					}
				}
				s.run.Sending = true
				s.run.Transfer, r.run.Transfer = &send, &receive
				done := make(chan error, 1)
				go func() { done <- s.operations.RunWorkspacePair(ctx, out, s.run) }()
				re := r.operations.RunWorkspacePair(ctx, in, r.run)
				se := <-done
				if ctx.Err() != nil || (se == nil) != success || (re == nil) != success {
					t.Fatalf("success=%v, send=%v receive=%v progress=%v", success, se, re, progress)
				}
				return out.bytes, progress
			}
			_, progress := transfer(1<<20, false, false)
			if len(progress) != 1 || progress[0] != 1<<20 {
				t.Fatal(progress)
			}
			if _, err := os.Stat(final); !os.IsNotExist(err) {
				t.Fatal("premature publish")
			}
			for i, n := range []pairNode{a, b} {
				saved, cp, e := peerupdate.ReviewWorkspaceFile(n.operations.localAppData, offer.ID, i == 0)
				if e != nil || cp.Offset != int64(i<<20) || cp.Key != old.Devices[old.Other()].Key || cp.SourceKey != old.Devices[old.Local].Key || !cp.Until.Equal(tx.Until) || saved.SHA256 != offer.SHA256 || saved.Bytes != offer.Size {
					t.Fatal("checkpoint readback", i, e)
				}
				if i == 0 {
					tx = peerupdate.WorkspaceFile{Name: saved.Name, Until: cp.Until, Restore: true}
				} else {
					rx = peerupdate.WorkspaceFile{Name: saved.Name, Until: cp.Until, Restore: true, Downloads: rx.Downloads}
				}
			}
			if mode == "replacement" {
				host, n, c := replaceConnector(t, ctx, a, b)
				approveChange(t, &host, &n, c, b.operations)
				exchangeLayout(t, ctx, host, n, c, c, true)
				a, b = host, n
				transfer(0, false, false)
				d := pairState(t, a).Document
				grant := appsettings.LayoutChange{Operation: v1.SeedID("grant", "file"), Expected: d.Revision, Replacement: v1.Replacement{
					Device: c.Replacement.Device, OldRole: c.Replacement.NewRole, Generation: 2, GrantOnly: true, Receive: v1.Permissions{Files: true}}}
				a.run.Review.Send = grant.Replacement.Receive
				b.run.Review.Receive = grant.Replacement.Receive
				approveChange(t, &a, &b, grant, nil)
				exchangeLayout(t, ctx, a, b, grant, grant, true)
				transfer(0, false, false)
				tx.Approval = peerupdate.FileReplacement{OfferID: offer.ID, Previous: old.Devices[old.Other()].Key, Current: c.Replacement.NewPin, Grant: d.Revision + 1}
				transfer(0, false, false)
				rx.Approval = tx.Approval
				rx.Approval.Grant--
				transfer(0, false, false)
				rx.Approval = tx.Approval
			}
			if mode == "tamper" {
				f, err := os.OpenFile(part, os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.WriteAt([]byte{0}, 17); err != nil {
					t.Fatal(err)
				}
				f.Close()
				n, got := transfer(0, false, false)
				if n >= 1<<20 || len(got) != 0 {
					t.Fatal("sent body after tamper", n, got)
				}
				if _, e := os.Stat(final); !os.IsNotExist(e) {
					t.Fatal("published corruption")
				}
				return
			}
			if mode == "collision" {
				if e := os.WriteFile(final, []byte("existing"), 0600); e != nil {
					t.Fatal(e)
				}
				transfer(0, false, false)
				got, e := os.ReadFile(final)
				if e != nil || string(got) != "existing" {
					t.Fatal("clobbered destination", e)
				}
				return
			}
			if mode == "receipt" {
				transfer(0, true, false)
				before, e := os.Stat(final)
				if e != nil {
					t.Fatal(e)
				}
				sent, got := transfer(0, false, true)
				after, e := os.Stat(final)
				if e != nil || !os.SameFile(before, after) || len(got) != 0 || sent >= 1<<20 {
					t.Fatal("duplicate publication", sent, got, e)
				}
			} else {
				sent, got := transfer(0, false, true)
				if len(got) != 2 || got[0] != 2<<20 || got[1] != offer.Size || sent >= len(data) || sent < len(data)-(1<<20) {
					t.Fatal("wrong range", sent, got)
				}
				t.Logf("%d bytes total, %d bytes on sender wire including TLS after restart", len(data), sent)
			}
			saved, e := os.ReadFile(final)
			if e != nil || sha256.Sum256(saved) != sum {
				t.Fatal("final hash", e)
			}
			names, e := os.ReadDir(dir)
			if e != nil || len(names) != 1 || names[0].Name() != tx.Name {
				t.Fatal("expected one file", e, names)
			}
		})
	}
}

// Retain the original sender checkpoint through multiple reviews. Even a
// successfully reopened spool must not become proof for a second rotation.
func TestWorkspaceFileScope(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	d := pairState(t, a).Document
	id := d.Other()
	base := a.operations.localAppData
	content := []byte("resume scope")
	sum := sha256.Sum256(content)
	offer := peerupdate.FileOffer{ID: v1.SeedID("offer", "scope"), Name: "scope.bin", Bytes: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
	request := peerupdate.WorkspaceFile{Name: offer.Name, Until: time.Now().UTC().Add(2 * time.Minute)}
	job, err := peerupdate.OpenWorkspaceFile(ctx, base, d, offer, request, true, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	spool := job.File().Name()
	job.Close()
	request.Restore = true
	check := func(name string, doc v1.Document, o peerupdate.FileOffer, r peerupdate.WorkspaceFile, want bool) {
		t.Helper()
		j, e := peerupdate.OpenWorkspaceFile(ctx, base, doc, o, r, true, nil)
		if j != nil {
			j.Close()
		}
		if (e == nil) != want {
			t.Fatalf("%s err=%v", name, e)
		}
	}
	check("same", d, offer, request, true)
	other := offer
	other.ID = v1.SeedID("offer", "missing")
	check("no evidence", d, other, request, false)
	other = offer
	other.SHA256 = d.Devices[id].Key
	check("content", d, other, request, false)
	late := request
	late.Until = late.Until.Add(time.Minute)
	check("extended", d, offer, late, false)
	late.Until = time.Now().Add(-time.Minute)
	check("expired", d, offer, late, false)
	changed := d.Clone()
	changed.Active = v1.SeedID("pair", "other")
	changed.Spaces[changed.Active] = changed.Spaces[d.Active]
	delete(changed.Spaces, d.Active)
	check("workspace", changed, offer, request, false)
	rotate := func(doc v1.Document, device, label string) v1.Document {
		t.Helper()
		key := sha256.Sum256([]byte(label))
		r := v1.Replacement{Device: device, OldRole: doc.Role(device), NewRole: v1.SeedID("role", label), Generation: doc.Devices[device].Generation, NewPin: hex.EncodeToString(key[:])}
		next, e := doc.ReplacePair(doc.Revision, r)
		if e != nil {
			t.Fatal(e)
		}
		grant := v1.Replacement{Device: device, OldRole: r.NewRole, Generation: r.Generation + 1, GrantOnly: true}
		if device == id {
			grant.Receive.Files = true
		} else {
			grant.Send.Files = true
		}
		next, e = next.ReplacePair(next.Revision, grant)
		if e != nil {
			t.Fatal(e)
		}
		return next
	}
	first := rotate(d, id, "first")
	request.Approval = peerupdate.FileReplacement{OfferID: offer.ID, Previous: d.Devices[id].Key, Current: first.Devices[id].Key, Grant: first.Revision}
	check("first", first, offer, request, true)
	wrong := request
	wrong.Approval.OfferID = other.SHA256[:32]
	check("wrong offer approval", first, offer, wrong, false)
	wrong = request
	wrong.Approval.Previous = d.Devices[d.Local].Key
	check("wrong previous pin", first, offer, wrong, false)
	sender := rotate(first, d.Local, "sender")
	request.Approval.Grant = sender.Revision
	check("sender changed", sender, offer, request, false)
	second := rotate(first, id, "second")
	request.Approval.Current = second.Devices[id].Key
	request.Approval.Grant = second.Revision
	check("two generations", second, offer, request, false)
	if e := os.WriteFile(spool, bytes.Repeat([]byte("x"), len(content)), 0600); e != nil {
		t.Fatal(e)
	}
	request.Approval = peerupdate.FileReplacement{}
	check("spool changed", d, offer, request, false)
}
