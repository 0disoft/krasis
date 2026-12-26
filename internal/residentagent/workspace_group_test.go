//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"net"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

type groupPort struct {
	pairPort
	x, y           int32
	reads, driftAt int
}

func (p *groupPort) SetCursorPosition(_ context.Context, x, y int32) error {
	p.x, p.y = x, y
	return nil
}
func (p *groupPort) CursorPosition(context.Context) (int32, int32, error) {
	p.reads++
	if p.reads == p.driftAt {
		return p.x + 1, p.y, nil
	}
	return p.x, p.y, nil
}

func TestGroupTransition(t *testing.T) {
	t.Run("rollback", func(t *testing.T) { testGroupTransition(t, false) })
	t.Run("cursorDrift", func(t *testing.T) { testGroupTransition(t, true) })
}
func testGroupTransition(t *testing.T, drift bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	a, b := p.nodes[0], p.nodes[1]
	state := pairState(t, a)
	q := p.requests[0]
	q.Intent = "group-status"
	q.Approval = ""
	res, e := p.clients[0].Cutover(ctx, q)
	if e != nil || res.Group == nil || res.Group.ID != state.GroupID() {
		t.Fatal(res, e)
	}
	cmd := v2.Command{Group: state.GroupID(), Revision: 1, Expected: state.Floor, ID: v1.SeedID("op", "upgrade")}
	for i := range p.requests {
		c := cmd
		p.requests[i].Group = &c
	}
	p.requests[1].Group.ID = v1.SeedID("op", "other")
	p.review(t, ctx, "upgrade")
	p.both(t, ctx, "peer_unconfirmed")
	if pairState(t, a).Modern() || pairState(t, b).Modern() {
		t.Fatal("mismatched agreement")
	}
	*p.requests[1].Group = cmd
	j, e := appsettings.OpenPairJournal(a.operations.localAppData)
	if e != nil {
		t.Fatal(e)
	}
	if e = j.PrepareChange("upgrade", cmd); e != nil {
		t.Fatal(e)
	}
	if e = j.Close(); e != nil {
		t.Fatal(e)
	}
	p.review(t, ctx, "upgrade")
	p.both(t, ctx, "upgrade_done")
	p.both(t, ctx, "upgrade_done")
	if pairState(t, a).Floor != cmd.Expected+1 || !pairState(t, b).Modern() {
		t.Fatal("not committed exactly once")
	}
	summary, e := p.clients[0].Readiness(ctx, q.Review.Peer)
	if e != nil || summary.Group == nil || summary.Group.ID != cmd.Group || summary.Group.Phase != "upgrade_done" {
		t.Fatal("group projection", e, summary.Group)
	}
	runPair(t, ctx, a, b, "reject")
	q.Intent = "input"
	if r, e := p.clients[0].Cutover(ctx, q); e != nil || r.Code != "blocked" {
		t.Fatal(r, e)
	}
	q.Intent = "swap"
	q.Group = &cmd
	if r, e := p.clients[0].Cutover(ctx, q); e != nil || r.Code != "unsupported" {
		t.Fatal(r, e)
	}
	cmd.Expected++
	cmd.ID = v1.SeedID("op", "input")
	samples := make(chan transport.Sample, 3)
	pos := &transport.Target{X: 65535, Y: 0}
	samples <- transport.Sample{Action: control.InputAction{Kind: control.InputPointerMove}, Target: pos}
	samples <- transport.Sample{Action: control.InputAction{Kind: control.InputButtonDown, Code: 1}, Target: pos}
	close(samples)
	port := &groupPort{pairPort: pairPort{make(chan uint32, 2), make(chan uint32, 2)}}
	a.run.Sending = true
	a.run.V3 = &GroupRun{Command: cmd, Samples: samples}
	b.run.Port = port
	b.run.V3 = &GroupRun{Command: cmd, Rect: control.MonitorRect{Left: -1920, Top: 10, Width: 1920, Height: 1080}}
	run := func() (error, error) {
		left, right := net.Pipe()
		done := make(chan error, 2)
		go func() { done <- a.operations.RunWorkspacePair(ctx, left, a.run) }()
		go func() { done <- b.operations.RunWorkspacePair(ctx, right, b.run) }()
		return <-done, <-done
	}
	if drift {
		port.driftAt = 2
		if x, y := run(); x == nil || y == nil || len(port.down) != 0 || len(port.up) != 0 {
			t.Fatal("clicked after cursor drift", x, y)
		}
		s := pairState(t, a)
		if !s.Outstanding || !s.Modern() || appsettings.LegacyInputAllowed(a.operations.localAppData) {
			t.Fatal("uncertain release was reused")
		}
		return
	}
	if x, y := run(); x != nil || y != nil {
		t.Fatal(x, y)
	}
	if port.x != -1 || port.y != 10 || len(port.down) != 1 || len(port.up) != 1 {
		t.Fatal("wrong placement or release", port)
	}
	if x, y := run(); x == nil || y == nil {
		t.Fatal("replay", x, y)
	}
	cmd.Expected++
	cmd.ID = v1.SeedID("op", "rollback")
	for i := range p.requests {
		*p.requests[i].Group = cmd
	}
	p.review(t, ctx, "rollback")
	p.both(t, ctx, "rollback_done")
	for _, n := range p.nodes {
		s := pairState(t, n)
		if s.Floor != cmd.Expected+1 || s.Modern() || s.Outstanding || s.Transition != nil || s.Digest != state.Digest {
			t.Fatal("rollback")
		}
	}
	a.run.V3 = nil
	b.run.V3 = nil
	runPair(t, ctx, a, b, "clean")
}

func (d *previewDesktop) BeginEntryConfirmation() (func(), error) { return func() {}, nil }
func (d *previewDesktop) VerifyEntryPosition(context.Context) error {
	d.events <- "verified"
	return nil
}
func (d *previewDesktop) VerifyClickPosition(ctx context.Context) error {
	return d.VerifyEntryPosition(ctx)
}
func (d *previewDesktop) MovePath(ctx context.Context, path control.PointerPath) error {
	if d.stall != nil && !d.stall.started.Swap(true) {
		close(d.stall.busy)
		select {
		case <-d.stall.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if d.load != nil {
		return d.load.place(ctx, path)
	}
	if d.rejectPath {
		d.events <- "mismatch"
		return application.ErrCursorEntryMismatch
	}
	x, y, ok := path.Target(control.MonitorRect{Width: 1000, Height: 1000}, 0, 0)
	if !ok {
		return control.ErrInvalidInputAction
	}
	return d.Move(ctx, x, y)
}
func TestNativePositionGroup(t *testing.T)  { testNativeGroup(t, "skip-positions") }
func TestNativeStrictGroup(t *testing.T)    { testNativeGroup(t, "session") }
func TestNativeConfirmedGroup(t *testing.T) { testNativeGroup(t, "entry-confirm") }
func TestNativeInputV4(t *testing.T)        { testNativeGroup(t, "session-v4") }
func TestMotionAddress(t *testing.T) {
	for _, path := range []string{"address", "address-mismatch", "address-unilateral", "address-idle", "address-cut"} {
		t.Run(path, func(t *testing.T) { testPaths(t, "session-v4", path) })
	}
}

func TestMotionPaths(t *testing.T) {
	for _, name := range []string{"split", "blocked", "one-sided", "ranges", "range-one-sided", "wayland-pair", "fallback"} {
		t.Run(name, func(t *testing.T) { testPaths(t, "session-v4", name) })
	}
}
func testNativeGroup(t *testing.T, mode string) { testPaths(t, mode, "single") }
func testPaths(t *testing.T, mode, path string) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	s := pairState(t, p.nodes[0])
	devices := [2]*previewDesktop{newPreviewDesktop(), newPreviewDesktop()}
	if path == "motion-load" {
		devices[1].load = new(motionLoad)
	}
	for i, n := range p.nodes {
		n.operations.runner = devices[i].runner(n)
		p.requests[i].Group = &v2.Command{Group: s.GroupID(), Revision: s.Document.Revision, Expected: s.Floor, ID: v1.SeedID("op", "upgrade")}
	}
	upgrade := "upgrade"
	if mode == "session-v4" {
		upgrade = "upgrade-v4"
	}
	p.review(t, ctx, upgrade)
	p.both(t, ctx, upgrade+"_done")
	for i := range p.nodes {
		g := p.requests[i].Group
		g.Expected++
		g.ID = v1.SeedID("op", "session")
	}
	if runtime.GOOS == "linux" && mode != "session" && mode != "session-v4" {
		t.Setenv("XDG_SESSION_TYPE", "wayland")
		q := p.requests[0]
		q.Intent, q.Approval = mode, ""
		if result, err := p.clients[0].Cutover(ctx, q); err != nil || result.Code != "unsupported" {
			t.Fatal("Wayland review", result.Code, err)
		}
		status := p.nodes[0].operations.groupStatus(pairState(t, p.nodes[0]))
		if status.EntryConfirmation || status.SkipPositions || !status.MultipleGroups || status.Outstanding {
			t.Fatal("Wayland capabilities", status)
		}
	}
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	repair := path == "repair-rejected" || path == "repair-burst" || path == "repair-control" || path == "repair" || path == "repair-held" || path == "repair-first"
	if repair {
		devices[0].sent = make(chan control.InputActionKind, 64)
	}
	stall := repair || path == "stalled" || path == "stalled-fault"
	address := path == "address-cut" || path == "address" || path == "address-mismatch" || path == "address-unilateral" || path == "address-idle"
	pause := path == "pause-timeout" || path == "pause-full" || path == "pause" || path == "pause-key" || path == "pause-unilateral"
	ranges := pause || address || path == "motion-load" || stall || path == "held-button" || path == "ranges" || path == "fallback"
	if path != "single" {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := uint16(l.Addr().(*net.TCPAddr).Port)
		if path == "blocked" {
			defer l.Close()
		} else {
			l.Close()
		}
		for i := range p.requests {
			if address && (i == 0 || path != "address-unilateral") {
				p.requests[i].MotionAddress = "127.0.0.2"
				if i == 1 && path == "address-mismatch" {
					p.requests[i].MotionAddress = "127.0.0.3"
				}
			}
			if address {
				devices[i].address = make(chan agent.Connection, 2)
			}
			devices[i].motion = make(chan bool, 2)
			devices[i].rejectPath = path == "fallback"
			p.requests[i].ReplaceMotion = ranges || path == "wayland-pair" || path == "range-one-sided" && i == 0
			if path != "one-sided" || i == 0 {
				p.requests[i].MotionPort = port
			}
		}
	}
	if path == "wayland-pair" {
		t.Setenv("XDG_SESSION_TYPE", "wayland")
	}
	if pause {
		devices[1].stall = &pauseDisplay{busy: make(chan struct{}), release: make(chan struct{})}
		devices[0].sent = make(chan control.InputActionKind, 4096)
		for i, n := range p.nodes {
			q := &p.requests[i]
			q.PauseMotion = i == 0 || path != "pause-unilateral"
			policy := n.operations.positionPolicy(q.Group.Group, q.Revision, control.MonitorRect{Width: 1000, Height: 1000}, true)
			policy.Replaced()
			for range 100 {
				policy.ObserveWait(time.Millisecond)
			}
		}
	}
	var stalled *motionStall
	var cutAddress func()
	if path == "address-cut" {
		stallMotion(t, ctx, p)
		cutAddress = relayAddress(t, ctx, p)
	}
	if stall {
		stalled = stallMotion(t, ctx, p)
	}
	p.review(t, ctx, mode)
	if path == "address" {
		changed := p.requests[0]
		for _, ip := range []string{"127.0.0.1", "192.168.1.2", "127.0.0.3"} {
			changed.MotionAddress = ip
			if res, e := p.clients[0].Cutover(ctx, changed); e != nil || res.Code == "input_starting" || res.Code == "review" {
				t.Fatal("reused address approval", ip, res.Code, e)
			}
		}
	}
	p.both(t, ctx, "input_starting")
	hooks := [2]previewHook{previewRead(t, ctx, devices[0].hooks), previewRead(t, ctx, devices[1].hooks)}
	if path != "single" {
		for _, d := range devices {
			if split := previewRead(t, ctx, d.motion); split != (ranges || path == "split" || path == "range-one-sided" || path == "wayland-pair") {
				t.Fatalf("path %s split=%v", path, split)
			}
		}
	}
	if path == "held-button" {
		hooks[0].cross(t, ctx, 0)
		previewRead(t, ctx, devices[1].armed)
		if !hooks[0].session.Offer(control.InputAction{Kind: control.InputButtonDown, Code: 1}) || previewRead(t, ctx, devices[1].events) != "verified" || previewRead(t, ctx, devices[1].events) != "+1" {
			t.Fatal("button not held")
		}
		result, err := p.nodes[0].operations.Disconnect(ctx, localapi.OperationRequest{})
		if err != nil || result.Code != "disconnected" {
			t.Fatal(result.Code, err)
		}
		if got := previewRead(t, ctx, devices[1].events); got != "-1" {
			t.Fatal("missing release", got)
		}
		for _, n := range p.nodes {
			n.operations.mu.Lock()
			end := n.operations.sessionDone
			n.operations.mu.Unlock()
			if end != nil {
				previewRead(t, ctx, end)
			}
			if state := pairState(t, n); state.Outstanding || state.Floor != s.Floor+2 {
				t.Fatal("button generation not released")
			}
		}
		return
	}
	expectedFloor := s.Floor + 2
	if pause {
		exercisePause(t, ctx, path, p, &hooks, devices)
		if path == "pause-key" || path == "pause-timeout" {
			expectedFloor++
		}
	}
	if repair {
		stalled.replace(t, ctx, path, &hooks, devices)
		if path == "repair-held" || path == "repair-control" || path == "repair-rejected" {
			expectedFloor++
		}
	} else if stalled != nil {
		if path == "stalled" {
			stalled.check(t, ctx, p, hooks, devices, expectedFloor)
			return
		}
		stalled.fail(t, ctx, &hooks, devices)
		expectedFloor++
	}
	if path == "fallback" {
		hooks[0].cross(t, ctx, 0)
		previewRead(t, ctx, devices[1].armed)
		if !hooks[0].session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 13}) || previewRead(t, ctx, devices[1].events) != "mismatch" {
			t.Fatal("missing position mismatch")
		}
		for i, d := range devices {
			hooks[i] = previewRead(t, ctx, d.hooks)
		}
		// The sink keeps rejecting paths. The regular round trip below must
		// therefore use a fresh strict session, without replaying the failed move.
		expectedFloor++
	}
	if path == "motion-load" {
		hooks[0].cross(t, ctx, 0)
		intent := previewRead(t, ctx, devices[1].armed)
		measureMotion(t, ctx, hooks[0], devices[1])
		devices[1].returns <- intent
		hooks[0].wait(t, ctx, false)
	}
	rounds := 1
	if mode == "entry-confirm" || mode == "skip-positions" || path == "ranges" || path == "pause" {
		rounds = 3
	}
	if path == "motion-load" {
		rounds = 0
	}
	if address {
		if path == "address-idle" {
			rounds = 0
		} else {
			hooks[0].cross(t, ctx, 0)
			intent := previewRead(t, ctx, devices[1].armed)
			conn := previewRead(t, ctx, devices[0].address).(*transport.PeerConnection)
			var longest time.Duration
			var repaired time.Duration
			cut := false
			// Allow the asynchronous TLS dial its full two-second budget even
			// when the first hundred placements finish before it.
			deadline := time.Now().Add(3 * time.Second)
			for n := 0; n < 100 || path == "address" && !conn.MotionAddressVerified() || cutAddress != nil && !cut; n++ {
				if time.Now().After(deadline) {
					t.Fatal("address handover not observed", n)
				}
				breakNow := !cut && cutAddress != nil && conn.MotionAddressVerified()
				if breakNow {
					cutAddress()
					cut = true
				}
				start := time.Now()
				if !hooks[0].session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: int32(n + 1)}) || previewRead(t, ctx, devices[1].events) != "move "+strconv.Itoa(n+1)+" 0" {
					t.Fatal("motion", n)
				}
				if breakNow {
					repaired = time.Since(start)
				} else {
					longest = max(longest, time.Since(start))
				}
				time.Sleep(4 * time.Millisecond)
			}
			if cutAddress != nil && (!cut || conn.MotionAddressVerified()) {
				t.Fatal("alternate path was not replaced")
			}
			t.Log("longest offer to placement", longest, "after forced disconnect", repaired)
			devices[1].returns <- intent
			hooks[0].wait(t, ctx, false)
		}
	}
	for range rounds {
		for i, h := range hooks {
			h.cross(t, ctx, i)
			d := devices[1-i]
			intent := previewRead(t, ctx, d.armed)
			if path == "pause" {
				intent.Height = control.NormalizeEdgeHeight(163, 0, 769)
				if !h.session.Offer(control.InputAction{Kind: control.InputButtonDown, Code: 1}) || previewRead(t, ctx, d.events) != "verified" || previewRead(t, ctx, d.events) != "+1" {
					t.Fatal("immediate click")
				}
				if !h.session.Offer(control.InputAction{Kind: control.InputButtonUp, Code: 1}) || previewRead(t, ctx, d.events) != "-1" {
					t.Fatal("immediate release")
				}
			}
			if !h.session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 7}) || previewRead(t, ctx, d.events) != "move 7 0" {
				t.Fatal("move")
			}
			if !h.session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: 30}) || previewRead(t, ctx, d.events) != "+30" {
				t.Fatal("press")
			}
			if !h.session.Offer(control.InputAction{Kind: control.InputKeyUp, Code: 30}) || previewRead(t, ctx, d.events) != "-30" {
				t.Fatal("release")
			}
			if mode == "entry-confirm" || mode == "skip-positions" || path == "ranges" || address {
				for click := range 2 {
					if !h.session.Offer(control.InputAction{Kind: control.InputButtonDown, Code: 1}) {
						t.Fatal("down")
					}
					if (click == 0 || path == "ranges" || address) && previewRead(t, ctx, d.events) != "verified" {
						t.Fatal("missing ordered confirmation")
					}
					if previewRead(t, ctx, d.events) != "+1" {
						t.Fatal("duplicate or skipped click")
					}
					if mode == "skip-positions" || path == "ranges" {
						for _, dx := range []int32{2, 3, 4} {
							if !h.session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: dx}) {
								t.Fatal("drag")
							}
						}
						for _, want := range []string{"move 2 0", "move 3 0", "move 4 0"} {
							if got := previewRead(t, ctx, d.events); got != want {
								t.Fatal("drag reordered", got, want)
							}
						}
					}
					if !h.session.Offer(control.InputAction{Kind: control.InputButtonUp, Code: 1}) || previewRead(t, ctx, d.events) != "-1" {
						t.Fatal("up")
					}
				}
			}
			d.returns <- intent
			h.wait(t, ctx, false)
		}
	}
	stopped := make(chan struct{}, 2)
	for _, n := range p.nodes {
		go func() { n.operations.Disconnect(ctx, localapi.OperationRequest{}); stopped <- struct{}{} }()
	}
	<-stopped
	<-stopped
	for _, n := range p.nodes {
		n.operations.mu.Lock()
		done := n.operations.sessionDone
		n.operations.mu.Unlock()
		if done != nil {
			previewRead(t, ctx, done)
		}
		if address {
			paths, err := productidentity.ResolveWindowsPaths(n.operations.localAppData)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(paths.Root, "launch", "motion-address-v1.json"))
			if path == "address" {
				var receipt appsettings.MotionAddressReceipt
				if err != nil || json.Unmarshal(b, &receipt) != nil || receipt.Term != expectedFloor || receipt.Address != net.JoinHostPort("127.0.0.2", strconv.Itoa(int(p.requests[0].MotionPort))) || receipt.PairDigest != s.Digest {
					t.Fatal("address receipt", err, receipt)
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("unconfirmed address saved", err)
			}
		}
		if state := pairState(t, n); state.Outstanding || state.Floor != expectedFloor {
			t.Fatal("unreleased group", state.Floor, expectedFloor)
		}
	}
}

// Simulate a later writer leaving a prepared exchange in a disposable
// profile. The 1.0 reader may recover it, but must never launch it.
func TestFrozenExchangeRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	n := p.nodes[0]
	s := pairState(t, n)
	id := func(x string) string { return v1.SeedID("exchange", x) }
	c := v2.Command{ID: id("swap"), Group: s.GroupID(), Revision: 1, Expected: s.Floor}
	before := []v2.Group{{ID: c.Group, Source: s.Document.Local, Target: s.Document.Other(), Revision: 1, Generation: s.Floor}, {ID: id("other"), Source: id("c"), Target: id("d"), Revision: 1, Generation: s.Floor}}
	after := append([]v2.Group(nil), before...)
	after[0].Target, after[1].Target = before[1].Target, before[0].Target
	s.Floor++
	s.Schema = v2.Schema
	after[0].Generation = s.Floor
	after[1].Generation = s.Floor
	x := &v2.Exchange{ID: c.ID, Phase: "prepared", Before: before, After: after}
	s.Transition = &appsettings.Transition{Command: c, Intent: "swap", Phase: x.Phase, Used: []string{c.ID}, Ledger: v2.Ledger{Groups: before, Swap: x}}
	base := n.operations.localAppData
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(paths.Root, "launch", "workspace-v1-pair.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"released", "committed", "committed"} {
		j, e := appsettings.OpenPairJournal(base)
		if e != nil {
			t.Fatal(e)
		}
		votes := map[string]v2.Vote{}
		for _, g := range before {
			for _, member := range []string{g.Source, g.Target} {
				votes[member] = v2.Vote{Digest: x.Digest(), Phase: phase, Released: true}
			}
		}
		if e = j.RecoverExchange(c, phase, votes); e != nil {
			t.Fatal(e)
		}
		if e = j.Close(); e != nil {
			t.Fatal(e)
		}
		state := pairState(t, n)
		next := v2.Command{ID: id("start"), Group: c.Group, Expected: s.Floor, Revision: 1}
		if state.Transition.Phase != phase || state.CheckChange("session", next) == nil || appsettings.LegacyInputAllowed(base) {
			t.Fatal("unsafe replay")
		}
	}
}

func TestEntryConfirmationGeometryChange(t *testing.T) {
	d := newPreviewDesktop()
	guard := &guardedProductInput{InputBoundaryPort: d}
	stop, e := guard.BeginEntryConfirmation()
	if e != nil {
		t.Fatal(e)
	}
	defer stop()
	if e = guard.VerifyEntryPosition(t.Context()); e != nil {
		t.Fatal(e)
	}
	if <-d.events != "verified" {
		t.Fatal("missing readback")
	}
	if e = guard.VerifyClickPosition(t.Context()); e != nil || <-d.events != "verified" {
		t.Fatal("missing click confirmation", e)
	}
	guard.geometry = func() error { return v1.ErrStale }
	if e = guard.Press(t.Context(), control.PressedToken{Kind: control.PressedMouseButton, Code: 1}); e == nil || len(d.events) != 0 {
		t.Fatal("geometry changed after receipt", e)
	}
	if e = guard.VerifyClickPosition(t.Context()); e == nil || len(d.events) != 0 {
		t.Fatal("verified click on changed screen", e)
	}
	if e = guard.VerifyEntryPosition(t.Context()); e == nil || len(d.events) != 0 {
		t.Fatal("geometry changed before receipt", e)
	}
}

func TestPositionPolicyRegression(t *testing.T) {
	o := new(Operations)
	rect := control.MonitorRect{Width: 1000, Height: 800}
	observe := o.positionPolicy("pair", 1, rect, false)
	for range 100 {
		observe.Replaced()
		if observe.ObserveWait(time.Millisecond) {
			t.Fatal("shadow mode interrupted")
		}
	}
	active := o.positionPolicy("pair", 1, rect, true)
	for i := range 200 {
		active.Replaced()
		if active.ObserveWait(30*time.Millisecond) != (i == 199) {
			t.Fatal("unexpected regression decision", i)
		}
	}
	stats := o.positions.Load()
	if stats.eligible.Load() != 100 || stats.replaced.Load() != 200 || !stats.fallback.Load() {
		t.Fatal("missing counters")
	}
	o.positionPolicy("pair", 2, rect, true)
	if o.positions.Load().baseline.Load() != 0 {
		t.Fatal("stale revision baseline")
	}
}
