package linuxclipboard

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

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
}

func (p *clipboardRecoveryPeer) Update(context.Context, localapi.UpdateRequest) (localapi.UpdateResult, error) {
	return localapi.UpdateResult{Schema: localapi.UpdateSchema, Code: "ok", Status: localapi.UpdateStatus{ClipboardPeer: p.fingerprint}}, nil
}

func (p *clipboardRecoveryPeer) Clipboard(ctx context.Context, r localapi.ClipboardRequest) (localapi.ClipboardResult, error) {
	if r.Peer != p.fingerprint || r.Action != "SYNC" {
		return localapi.ClipboardResult{}, errors.New("clipboard recovery changed the selected peer")
	}
	result := localapi.ClipboardResult{Code: "ok"}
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
	select {
	case result.Value = <-p.received:
	default:
	}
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

func TestWaylandRecoversClipboardForSamePeerAfterSessionCloses(t *testing.T) {
	const ubuntuText = "Ubuntu after recovery"
	const windowsText = "Windows after recovery"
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
		if err := f.ownerChange(true, textMime); err != nil {
			return dbus.MakeFailedError(err)
		}
		claimed <- struct{}{}
		return nil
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
		RunWayland(ctx, control, root, func(err error) { failures <- err })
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
	if got := receiveRecoveryEvent(t, ctx, selected); got != "" {
		t.Fatal("initial session unexpectedly restored an approval")
	}
	if err := f.conn.Emit(fixtureSession, "org.freedesktop.portal.Session.Closed", options{}); err != nil {
		t.Fatal(err)
	}
	if err := receiveRecoveryEvent(t, ctx, failures); !errors.Is(err, errPortalSessionLost) {
		t.Fatal(err)
	}
	for receiveRecoveryEvent(t, ctx, peer.synced) < 2 {
	}
	if got := receiveRecoveryEvent(t, ctx, selected); got != testRestoreOne {
		t.Fatal("replacement session did not reuse the prior portal grant")
	}

	if err := f.ownerChange(false, textMime); err != nil {
		t.Fatal(err)
	}
	if got := receiveRecoveryEvent(t, ctx, peer.sent); got != ubuntuText {
		t.Fatalf("first local copy got %q", got)
	}
	peer.received <- peerupdate.ClipboardValue{ID: strings.Repeat("b", 32), Text: windowsText}
	receiveRecoveryEvent(t, ctx, claimed)
	if err := f.conn.Emit(portalPath, clip+"SelectionTransfer", fixtureSession, textMime, uint32(1)); err != nil {
		t.Fatal(err)
	}
	if !waitPortalWriteDone(t, ctx, f) {
		t.Fatal("first paste of the peer's text failed")
	}
	pasteWrite.Close()
	if got, err := io.ReadAll(pasteRead); err != nil || string(got) != windowsText {
		t.Fatalf("first paste got %q: %v", got, err)
	}
	if got := generation.Load(); got != 2 {
		t.Fatalf("clipboard recovered with %d sessions", got)
	}
}

func TestPortalRetriesOwnerLossButStopsWhenApprovalIsCancelled(t *testing.T) {
	first := &portalFixture{}
	ctx := newPortalFixture(t, 2, first)
	root := privateTokenRoot(t)
	firstSession, err := openPortal(ctx, root, nil)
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
	supervisePortal(ctx, func(ctx context.Context) error {
		session, err := openPortal(ctx, root, nil)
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
	})
	if starts.Load() != 1 || len(failures) != 2 || !errors.Is(failures[0], errPortalSessionLost) || errors.Is(failures[1], errPortalSessionLost) {
		t.Fatalf("unexpected recovery or cancelled approval retried: %d starts, %v", starts.Load(), failures)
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
		session, err := openPortal(ctx, root, nil)
		if session != nil {
			session.close()
		}
		return err
	}, func(err error) { failures = append(failures, err) })
	if calls.Load() != 2 || len(failures) != 1 || !errors.Is(failures[0], errPortalSessionLost) {
		t.Fatalf("clipboard preflight did not recover: %d calls, %v", calls.Load(), failures)
	}
	if got := receiveRecoveryEvent(t, ctx, selected); got != testRestoreOne {
		t.Fatal("transient failure discarded the saved approval")
	}
}
