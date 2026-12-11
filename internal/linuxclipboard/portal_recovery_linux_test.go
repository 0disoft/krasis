package linuxclipboard

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/godbus/dbus/v5"
)

type clipboardRecoveryPeer struct {
	localapi.Operations
	fingerprint string
	generation  *atomic.Int32
	synced      chan int32
	sent        chan string
	received    chan peerupdate.ClipboardValue
	applied     chan clipboardRecoveryAck
	reports     atomic.Int32
	mu          sync.Mutex
	pending     peerupdate.ClipboardValue
}

type clipboardRecoveryAck struct {
	id         string
	generation int32
}

func (p *clipboardRecoveryPeer) Update(context.Context, localapi.UpdateRequest) (localapi.UpdateResult, error) {
	return localapi.UpdateResult{Schema: localapi.UpdateSchema, Code: "ok", Status: localapi.UpdateStatus{ClipboardPeer: p.fingerprint}}, nil
}

func (p *clipboardRecoveryPeer) Clipboard(ctx context.Context, r localapi.ClipboardRequest) (localapi.ClipboardResult, error) {
	if r.Peer != p.fingerprint {
		return localapi.ClipboardResult{}, errors.New("clipboard recovery changed the selected peer")
	}
	result := localapi.ClipboardResult{Code: "ok"}
	if r.Action == "REPORT" {
		p.reports.Add(1)
		return result, nil
	}
	if r.Action != "SYNC" {
		return localapi.ClipboardResult{}, errors.New("unexpected clipboard action")
	}
	if r.Text != nil {
		select {
		case p.sent <- *r.Text:
		case <-ctx.Done():
			return localapi.ClipboardResult{}, ctx.Err()
		}
	}
	select {
	case p.synced <- p.generation.Load():
	default:
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending.ID == "" {
		select {
		case p.pending = <-p.received:
		default:
		}
	}
	if r.Ack != "" {
		if r.Ack != p.pending.ID {
			return localapi.ClipboardResult{}, errors.New("unexpected clipboard receipt")
		}
		p.pending = peerupdate.ClipboardValue{}
		p.applied <- clipboardRecoveryAck{id: r.Ack, generation: p.generation.Load()}
	}
	result.Value = p.pending
	return result, nil
}

func receiveRecoveryEvent[T any](t *testing.T, ctx context.Context, events <-chan T) T {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		var zero T
		return zero
	}
}

const (
	clipboardClosedSignal = "Closed signal"
	clipboardLostOnRead   = "Invalid session on SelectionRead"
	clipboardLostOnApply  = "Invalid session on SetSelection"
)

func TestWaylandRecoversClipboardForSamePeerAfterSessionLoss(t *testing.T) {
	for _, loss := range []string{clipboardClosedSignal, clipboardLostOnRead, clipboardLostOnApply} {
		t.Run(loss, func(t *testing.T) { testWaylandClipboardRecovery(t, loss) })
	}
}

func testWaylandClipboardRecovery(t *testing.T, loss string) {
	t.Helper()
	const ubuntuText = "Ubuntu after recovery"
	incoming := peerupdate.ClipboardValue{ID: testReceipt, Text: "Windows after recovery"}
	incomingMIME := textMime
	wantPaste := []byte(incoming.Text)
	if loss == clipboardLostOnApply {
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
			t.Fatal(err)
		}
		incoming.Text, incoming.Format, incoming.Data = "", "png", encoded.Bytes()
		incomingMIME, wantPaste = pngMIME, incoming.Data
	}
	localRead, localWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer localRead.Close()
	if _, err := localWrite.WriteString(ubuntuText); err != nil {
		localWrite.Close()
		t.Fatal(err)
	}
	localWrite.Close()
	pasteRead, pasteWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pasteRead.Close()
	defer pasteWrite.Close()

	var generation atomic.Int32
	selected := make(chan string, 2)
	claimed := make(chan struct{}, 1)
	f := &portalFixture{
		files:          map[string]dbus.UnixFD{textMime: dbus.UnixFD(localRead.Fd())},
		selectionWrite: dbus.UnixFD(pasteWrite.Fd()),
		writeDone:      make(chan bool, 1),
		onSelect: func(opts options) *dbus.Error {
			token, _ := opts["restore_token"].Value().(string)
			select {
			case selected <- token:
			default:
				return dbus.NewError("org.test.UnexpectedSelect", nil)
			}
			return nil
		},
		startResult: func() (uint32, options) {
			if generation.Add(1) == 1 {
				return 0, clipboardGrant(testRestoreOne)
			}
			return 0, clipboardGrant(testRestoreTwo)
		},
	}
	f.onSetSelection = func() *dbus.Error {
		if loss == clipboardLostOnApply && generation.Load() == 1 {
			return dbus.NewError("org.freedesktop.DBus.Error.AccessDenied", []any{"Invalid session"})
		}
		if err := f.ownerChange(true, incomingMIME); err != nil {
			return dbus.MakeFailedError(err)
		}
		select {
		case claimed <- struct{}{}:
			return nil
		default:
			return dbus.NewError("org.test.UnexpectedSetSelection", nil)
		}
	}
	if loss == clipboardLostOnRead {
		f.onSelectionRead = func() *dbus.Error {
			if generation.Load() == 1 {
				return dbus.NewError("org.freedesktop.DBus.Error.AccessDenied", []any{"Invalid session"})
			}
			return nil
		}
	}
	ctx := newPortalFixture(t, 2, f)
	ctx, stop := context.WithCancel(ctx)
	control, root := privateTokenRoot(t), privateTokenRoot(t)
	peer := &clipboardRecoveryPeer{
		fingerprint: strings.Repeat("a", 64),
		generation:  &generation,
		synced:      make(chan int32, 1),
		sent:        make(chan string, 1),
		received:    make(chan peerupdate.ClipboardValue, 1),
		applied:     make(chan clipboardRecoveryAck, 1),
	}
	access, err := peerupdate.Open(root, localapi.AgentGeneration)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	defer access.Close()
	if err := access.SetClipboardPeer(peer.fingerprint); err != nil {
		stop()
		t.Fatal(err)
	}
	server, err := localapi.Listen(control, peer)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Run(ctx) }()
	done := make(chan struct{})
	failures := make(chan error, 3)
	go func() {
		defer close(done)
		RunWayland(ctx, control, root, access, func(err error) {
			select {
			case failures <- err:
			case <-ctx.Done():
			}
		})
	}()
	defer func() {
		stop()
		<-done
		if err := <-serverDone; err != nil {
			t.Error(err)
		}
	}()
	if got := receiveRecoveryEvent(t, ctx, peer.synced); got != 1 {
		t.Fatalf("initial clipboard session = %d", got)
	}
	if _, state, _, _ := access.DesktopClipboardStatus(time.Now()); state != peerupdate.ClipboardReady {
		t.Fatalf("approved portal status = %q", state)
	}
	if got := receiveRecoveryEvent(t, ctx, selected); got != "" {
		t.Fatal("initial session unexpectedly restored an approval")
	}
	switch loss {
	case clipboardClosedSignal:
		if err := f.conn.Emit(fixtureSession, "org.freedesktop.portal.Session.Closed", options{}); err != nil {
			t.Fatal(err)
		}
	case clipboardLostOnRead:
		if err := f.ownerChange(false, textMime); err != nil {
			t.Fatal(err)
		}
	case clipboardLostOnApply:
		// Queue once before the failure. The resident must see an ACK
		// before it can retire this delivery.
		peer.received <- incoming
	}
	if err := receiveRecoveryEvent(t, ctx, failures); !errors.Is(err, errPortalSessionLost) {
		t.Fatal(err)
	}
	for receiveRecoveryEvent(t, ctx, peer.synced) < 2 {
	}
	if selected, state, _, _ := access.DesktopClipboardStatus(time.Now()); selected != peer.fingerprint || state != peerupdate.ClipboardReady {
		t.Fatalf("replacement portal status = %q", state)
	}
	if got := receiveRecoveryEvent(t, ctx, selected); got != testRestoreOne {
		t.Fatal("replacement session did not reuse the prior portal grant")
	}

	assertLocalCopy := func() {
		t.Helper()
		if err := f.ownerChange(false, textMime); err != nil {
			t.Fatal(err)
		}
		if got := receiveRecoveryEvent(t, ctx, peer.sent); got != ubuntuText {
			t.Fatalf("first local copy got %q", got)
		}
	}
	if loss != clipboardLostOnApply {
		assertLocalCopy()
		peer.received <- incoming
	}
	receiveRecoveryEvent(t, ctx, claimed)
	if err := f.conn.Emit(portalPath, clip+"SelectionTransfer", fixtureSession, incomingMIME, uint32(1)); err != nil {
		t.Fatal(err)
	}
	if !waitPortalWriteDone(t, ctx, f) {
		t.Fatal("first paste of the peer's text failed")
	}
	pasteWrite.Close()
	if got, err := io.ReadAll(pasteRead); err != nil || !bytes.Equal(got, wantPaste) {
		t.Fatalf("first paste got %d bytes, want %d: %v", len(got), len(wantPaste), err)
	}
	wantAck := clipboardRecoveryAck{id: incoming.ID, generation: 2}
	if got := receiveRecoveryEvent(t, ctx, peer.applied); got != wantAck {
		t.Fatalf("application receipt = %+v, want %+v", got, wantAck)
	}
	if got := peer.reports.Load(); got != 0 {
		t.Fatalf("recoverable session loss produced %d application failure reports", got)
	}
	if loss == clipboardLostOnApply {
		assertLocalCopy()
	}
	if got := generation.Load(); got != 2 {
		t.Fatalf("clipboard recovered with %d sessions", got)
	}
}

func TestPortalRetriesOwnerLossButStopsWhenApprovalIsCancelled(t *testing.T) {
	first := &portalFixture{}
	ctx := newPortalFixture(t, 2, first)
	root := privateTokenRoot(t)
	firstSession, err := openPortal(ctx, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer firstSession.close()
	if _, err := first.conn.ReleaseName(desktop); err != nil {
		t.Fatal(err)
	}
	receiveRecoveryEvent(t, ctx, firstSession.ctx.Done())

	var starts atomic.Int32
	var failures []error
	var states []peerupdate.ClipboardAccess
	supervisePortal(ctx, func(ctx context.Context) error {
		session, err := openPortal(ctx, root, nil, nil)
		if session != nil {
			session.close()
		}
		return err
	}, func(err error) {
		failures = append(failures, err)
		if len(failures) == 1 {
			publishPortalFixture(t, 2, &portalFixture{startResult: func() (uint32, options) {
				starts.Add(1)
				return 1, options{}
			}})
		}
	}, func(state peerupdate.ClipboardAccess) { states = append(states, state) })
	if starts.Load() != 1 || len(failures) != 2 || !errors.Is(failures[0], errPortalSessionLost) || errors.Is(failures[1], errPortalSessionLost) {
		t.Fatalf("unexpected recovery or cancelled approval retried: %d starts, %v", starts.Load(), failures)
	}
	if states[len(states)-1] != peerupdate.ClipboardPermissionRequired {
		t.Fatalf("cancelled approval state = %v", states)
	}
}

func TestPortalPreflightRetriesWithoutConsumingRestoreToken(t *testing.T) {
	var calls atomic.Int32
	selected := make(chan string, 1)
	ctx := newPortalFixture(t, 2, &portalFixture{
		onClipboardRequest: func() *dbus.Error {
			if calls.Add(1) == 1 {
				return dbus.NewError("org.freedesktop.portal.Error.Failed", []any{"Invalid state"})
			}
			return nil
		},
		onSelect: func(opts options) *dbus.Error {
			token, _ := opts["restore_token"].Value().(string)
			selected <- token
			return nil
		},
	})
	root := privateTokenRoot(t)
	if err := os.WriteFile(filepath.Join(root, clipboardRestoreFile), []byte(testRestoreOne), 0o600); err != nil {
		t.Fatal(err)
	}
	var failures []error
	supervisePortal(ctx, func(ctx context.Context) error {
		session, err := openPortal(ctx, root, nil, nil)
		if session != nil {
			session.close()
		}
		return err
	}, func(err error) { failures = append(failures, err) }, func(peerupdate.ClipboardAccess) {})
	if calls.Load() != 2 || len(failures) != 1 || !errors.Is(failures[0], errPortalSessionLost) {
		t.Fatalf("clipboard preflight did not recover: %d calls, %v", calls.Load(), failures)
	}
	if got := receiveRecoveryEvent(t, ctx, selected); got != testRestoreOne {
		t.Fatal("transient failure discarded the saved approval")
	}
}

func TestWaylandPermissionRetryKeepsTheSelectedPeer(t *testing.T) {
	awaiting := make(chan struct{}, 1)
	approve := make(chan struct{})
	grant := sync.OnceFunc(func() { close(approve) })
	var attempts atomic.Int32
	base := newPortalFixture(t, 2, &portalFixture{
		startResult: func() (uint32, options) {
			if attempts.Add(1) == 1 {
				return 1, options{}
			}
			awaiting <- struct{}{}
			<-approve
			return 0, clipboardGrant(testRestoreOne)
		},
	})
	ctx, stop := context.WithCancel(base)
	defer stop()
	root := privateTokenRoot(t)
	manager, err := peerupdate.Open(root, localapi.AgentGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	peer := strings.Repeat("c", 64)
	if err := manager.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	control := privateTokenRoot(t)
	done := make(chan struct{})
	go func() { defer close(done); RunWayland(ctx, control, root, manager, nil) }()
	defer func() { stop(); <-done }()
	defer grant()
	waitForState := func(want peerupdate.ClipboardAccess) {
		t.Helper()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			selected, state, _, _ := manager.DesktopClipboardStatus(time.Now())
			if selected != peer {
				t.Fatal("clipboard selection changed")
			}
			if state == want {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("clipboard state = %q, expected %q", state, want)
			case <-tick.C:
			}
		}
	}
	waitForState(peerupdate.ClipboardPermissionRequired)
	if !manager.RetryClipboardAccess(peer) || manager.RetryClipboardAccess(peer) {
		t.Fatal("permission retry was not accepted exactly once")
	}
	receiveRecoveryEvent(t, ctx, awaiting)
	waitForState(peerupdate.ClipboardWaitingPermission)
	grant()
	waitForState(peerupdate.ClipboardReady)
	if attempts.Load() != 2 {
		t.Fatalf("unexpected approval attempts: %d", attempts.Load())
	}
}

func TestPortalApprovalTimeoutBecomesAnExplicitRetryState(t *testing.T) {
	unblock := make(chan struct{})
	ctx := newPortalFixture(t, 2, &portalFixture{
		startResult: func() (uint32, options) {
			<-unblock
			return 0, clipboardGrant("")
		},
	})
	defer close(unblock)
	root := privateTokenRoot(t)
	var states []peerupdate.ClipboardAccess
	publish := func(state peerupdate.ClipboardAccess) { states = append(states, state) }
	var failure error
	supervisePortal(ctx, func(ctx context.Context) error {
		attempt, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		p, err := openPortal(attempt, root, nil, func() { publish(peerupdate.ClipboardWaitingPermission) })
		if p != nil {
			p.close()
		}
		return err
	}, func(err error) { failure = err }, publish)
	want := []peerupdate.ClipboardAccess{peerupdate.ClipboardRecovering, peerupdate.ClipboardWaitingPermission, peerupdate.ClipboardPermissionExpired}
	if !errors.Is(failure, errClipboardApprovalExpired) || !slices.Equal(states, want) {
		t.Fatalf("timeout = %v, states = %v", failure, states)
	}
}
