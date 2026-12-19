// Wayland clipboard access uses a compositor-approved, clipboard-only portal
// session. It requests neither input injection devices nor screen streams.
package linuxclipboard

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/securefs"
	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

const desktop = "org.freedesktop.portal.Desktop"
const portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
const remoteDesktop = "org.freedesktop.portal.RemoteDesktop"
const rd = remoteDesktop + "."
const clip = "org.freedesktop.portal.Clipboard."

type options = map[string]dbus.Variant

var (
	errClipboardApprovalExpired  = errors.New("clipboard permission timed out; desktop may not support clipboard-only approval")
	errClipboardApprovalRequired = errors.New("clipboard permission was cancelled, denied, or not available")
)

type portalAccess interface {
	ClipboardAccessTarget() peerupdate.ClipboardAccessTarget
	SetClipboardAccess(peerupdate.ClipboardAccessTarget, peerupdate.ClipboardAccess)
}

// A selected peer owns at most one clipboard session. Recover terminal
// transport failures while that peer remains selected. A denied, cancelled or
// expired permission request requires another explicit user action.
func RunWayland(ctx context.Context, dir, root string, access portalAccess, report func(error)) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var current peerupdate.ClipboardAccessTarget
	retire := func() {}
	defer func() { retire() }()
	for {
		target := access.ClipboardAccessTarget()
		if target != current {
			retire()
			current = target
			retire = func() {}
			if target.Peer != "" {
				retire = startPortalWorker(ctx, dir, root, target.Peer, report, func(state peerupdate.ClipboardAccess) {
					access.SetClipboardAccess(target, state)
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func startPortalWorker(parent context.Context, dir, root, peer string, report func(error), publish func(peerupdate.ClipboardAccess)) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		supervisePortal(ctx, func(ctx context.Context) error {
			return servePortal(ctx, dir, root, peer, report, publish)
		}, report, publish)
	}()
	return func() { cancel(); <-done }
}

func supervisePortal(ctx context.Context, run func(context.Context) error, report func(error), publish func(peerupdate.ClipboardAccess)) {
	const maxDelay = 16 * time.Second
	delay := time.Second
	for ctx.Err() == nil {
		publish(peerupdate.ClipboardRecovering)
		started := time.Now()
		err := run(ctx)
		if ctx.Err() != nil || err == nil {
			return
		}
		if report != nil {
			report(err)
		}
		if !errors.Is(err, errPortalSessionLost) {
			state := peerupdate.ClipboardUnavailable
			if errors.Is(err, errClipboardApprovalExpired) {
				state = peerupdate.ClipboardPermissionExpired
			} else if errors.Is(err, errClipboardApprovalRequired) {
				state = peerupdate.ClipboardPermissionRequired
			}
			publish(state)
			return
		}
		publish(peerupdate.ClipboardRecovering)
		if time.Since(started) >= maxDelay {
			delay = time.Second
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(2*delay, maxDelay)
	}
}

type portalClipboard struct {
	bus           *dbus.Conn
	obj           dbus.BusObject
	session       dbus.ObjectPath
	signals       chan *dbus.Signal
	owner         string
	ctx           context.Context
	cancel        context.CancelFunc
	mu            sync.Mutex
	obs           observation
	formats       []string
	selection     peerupdate.ClipboardValue
	awaitingOwner bool
	// Bound concurrent pipe writes from local paste clients.
	slots chan struct{}
	wg    sync.WaitGroup
}

func servePortal(ctx context.Context, dir, root, peer string, report func(error), publish func(peerupdate.ClipboardAccess)) error {
	p, err := openPortal(ctx, root, report, func() { publish(peerupdate.ClipboardWaitingPermission) })
	if err != nil {
		return err
	}
	defer p.close()
	publish(peerupdate.ClipboardReady)
	timer := time.NewTicker(250 * time.Millisecond)
	defer timer.Stop()
	worker := pump{}
	for {
		client, err := localapi.OpenClient(dir)
		if err == nil {
			step, cancel := context.WithTimeout(p.ctx, 15*time.Second)
			err = worker.stepForPeer(step, client, p, peer)
			cancel()
			if errors.Is(err, errPeerChanged) {
				return nil
			}
			if errors.Is(err, errPortalSessionLost) {
				return err
			}
		}
		select {
		case <-p.ctx.Done():
			return errPortalSessionLost
		case <-timer.C:
		}
	}
}

func openPortal(ctx context.Context, root string, report func(error), waiting func()) (*portalClipboard, error) {
	bus, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("%w: could not connect to the desktop bus", errPortalSessionLost)
	}
	lifetime, cancel := context.WithCancel(ctx)
	p := &portalClipboard{bus: bus, signals: make(chan *dbus.Signal, 64), ctx: lifetime, cancel: cancel, slots: make(chan struct{}, 4)}
	success := false
	defer func() {
		if !success {
			p.close()
		}
	}()
	setup, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	bus.Signal(p.signals)
	if err = bus.AddMatchSignalContext(setup, dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, desktop)); err != nil {
		return nil, fmt.Errorf("%w: could not watch the desktop portal", errPortalSessionLost)
	}
	if err = p.findPortalOwner(setup); err != nil {
		return nil, err
	}

	p.obj = bus.Object(p.owner, portalPath)
	for _, iface := range []string{"org.freedesktop.portal.Request", "org.freedesktop.portal.Session", "org.freedesktop.portal.Clipboard"} {
		if err = bus.AddMatchSignalContext(setup, dbus.WithMatchSender(p.owner), dbus.WithMatchInterface(iface)); err != nil {
			return nil, fmt.Errorf("%w: could not watch the clipboard session", errPortalSessionLost)
		}
	}
	values, err := p.request(setup, rd+"CreateSession", options{"session_handle_token": dbus.MakeVariant("krasisclip_" + rand.Text())})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: clipboard session creation timed out", errPortalSessionLost)
		}
		return nil, err
	}
	handle, ok := values["session_handle"].Value().(string)
	if !ok {
		if path, valid := values["session_handle"].Value().(dbus.ObjectPath); valid {
			handle = string(path)
		}
	}
	p.session = dbus.ObjectPath(handle)
	if !p.session.IsValid() || !strings.HasPrefix(handle, string(portalPath)+"/session/") {
		return nil, errors.New("invalid portal session")
	}
	// Check clipboard availability before taking the single-use restore token.
	if err = p.obj.CallWithContext(setup, clip+"RequestClipboard", 0, p.session, options{}).Err; err != nil {
		if portalTransportError(err) || errors.Is(err, context.DeadlineExceeded) || portalInvalidState(err) {
			return nil, fmt.Errorf("%w: clipboard interface unavailable", errPortalSessionLost)
		}
		return nil, errors.New("desktop portal did not accept clipboard-only access")
	}
	selectOptions := options{"types": dbus.MakeVariant(uint32(0))}
	var store *securefs.Directory
	if version, e := p.remoteDesktopVersion(setup); e == nil && version >= 2 {
		store, e = peercredentials.OpenProtectedDirectory(root, false)
		if e != nil {
			if report != nil {
				report(errors.New("clipboard permission cannot be remembered: private storage unavailable"))
			}
		} else {
			defer store.Close()
			token, e := takeClipboardRestoreToken(store)
			if e != nil && report != nil {
				report(errors.New("could not load saved clipboard permission; approve it again if prompted"))
			}
			selectOptions["persist_mode"] = dbus.MakeVariant(uint32(2))
			if token != "" {
				selectOptions["restore_token"] = dbus.MakeVariant(token)
			}
		}
	}
	values, err = p.startClipboardSession(setup, ctx, selectOptions, waiting)
	if err != nil {
		return nil, err
	}
	if store != nil {
		if token, _ := values["restore_token"].Value().(string); validClipboardRestoreToken(token) {
			if err := saveClipboardRestoreToken(store, token); err != nil && report != nil {
				report(errors.New("clipboard is available, but permission could not be remembered"))
			}
		}
	}
	p.wg.Add(1)
	go p.listen()
	success = true
	return p, nil
}

func (p *portalClipboard) findPortalOwner(ctx context.Context) error {
	const getOwner = "org.freedesktop.DBus.GetNameOwner"
	bus := p.bus.BusObject()
	err := bus.CallWithContext(ctx, getOwner, 0, desktop).Store(&p.owner)
	if dbusErr, ok := errors.AsType[dbus.Error](err); ok && dbusErr.Name == "org.freedesktop.DBus.Error.NameHasNoOwner" {
		// Use normal D-Bus activation when the desktop portal is absent.
		err = bus.CallWithContext(ctx, "org.freedesktop.DBus.StartServiceByName", 0, desktop, uint32(0)).Err
		if err == nil {
			err = bus.CallWithContext(ctx, getOwner, 0, desktop).Store(&p.owner)
		}
	}
	if err != nil {
		return fmt.Errorf("%w: desktop portal unavailable", errPortalSessionLost)
	}
	return nil
}

func portalTransportError(err error) bool {
	if errors.Is(err, dbus.ErrClosed) {
		return true
	}
	dbusErr, ok := errors.AsType[dbus.Error](err)
	if !ok {
		return false
	}
	switch dbusErr.Name {
	case "org.freedesktop.DBus.Error.NameHasNoOwner", "org.freedesktop.DBus.Error.ServiceUnknown",
		"org.freedesktop.DBus.Error.Disconnected", "org.freedesktop.DBus.Error.NoReply":
		return true
	}
	return false
}

func portalInvalidState(err error) bool {
	dbusErr, ok := errors.AsType[dbus.Error](err)
	return ok && dbusErr.Name == "org.freedesktop.portal.Error.Failed" && len(dbusErr.Body) == 1 && dbusErr.Body[0] == "Invalid state"
}

func (p *portalClipboard) ownerLost(s *dbus.Signal) bool {
	return s.Sender == "org.freedesktop.DBus" && s.Name == "org.freedesktop.DBus.NameOwnerChanged" &&
		len(s.Body) == 3 && s.Body[0] == desktop && s.Body[1] == p.owner && s.Body[2] != p.owner
}

func (p *portalClipboard) remoteDesktopVersion(ctx context.Context) (uint32, error) {
	var v dbus.Variant
	if err := p.obj.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, remoteDesktop, "version").Store(&v); err != nil {
		return 0, err
	}
	version, _ := v.Value().(uint32)
	return version, nil
}

func (p *portalClipboard) startClipboardSession(setup, ctx context.Context, selectOptions options, waiting func()) (options, error) {
	if _, err := p.request(setup, rd+"SelectDevices", selectOptions, p.session); err != nil {
		// Do not propagate a portal error that might quote the restore token.
		if errors.Is(err, errPortalSessionLost) || errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: device selection interrupted", errPortalSessionLost)
		}
		return nil, errors.New("could not request clipboard-only portal access")
	}
	approval, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	if waiting != nil {
		waiting()
	}
	values, err := p.request(approval, rd+"Start", nil, p.session, "")
	if err != nil {
		if errors.Is(approval.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, errClipboardApprovalExpired
		}
		if errors.Is(err, errPortalSessionLost) {
			return nil, err
		}
		return nil, errClipboardApprovalRequired
	}
	if enabled, _ := values["clipboard_enabled"].Value().(bool); !enabled {
		return nil, errClipboardApprovalRequired
	}
	if devices, ok := values["devices"].Value().(uint32); !ok || devices != 0 {
		return nil, errors.New("portal did not grant clipboard-only access")
	}
	if value, ok := values["streams"]; ok {
		var streams []struct {
			ID         uint32
			Properties options
		}
		if value.Signature().String() != "a(ua{sv})" || dbus.Store([]any{value.Value()}, &streams) != nil || len(streams) != 0 {
			return nil, errors.New("portal did not grant clipboard-only access")
		}
	}
	return values, nil
}

func (p *portalClipboard) request(ctx context.Context, method string, opts options, args ...any) (options, error) {
	// A backend may still own the previous Request object when it receives
	// the next call. The session token is separate from each request token.
	requestOptions := make(options, len(opts)+1)
	maps.Copy(requestOptions, opts)
	requestOptions["handle_token"] = dbus.MakeVariant("krasis_" + rand.Text())
	args = append(args, requestOptions)
	var path dbus.ObjectPath
	if err := p.obj.CallWithContext(ctx, method, 0, args...).Store(&path); err != nil {
		if portalTransportError(err) {
			return nil, errPortalSessionLost
		}
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-p.bus.Context().Done():
			return nil, errPortalSessionLost
		case s := <-p.signals:
			if s == nil || p.ownerLost(s) {
				return nil, errPortalSessionLost
			}
			if s.Sender != p.owner || s.Path != path || s.Name != "org.freedesktop.portal.Request.Response" || len(s.Body) != 2 {
				continue
			}
			code, ok := s.Body[0].(uint32)
			values, valid := s.Body[1].(options)
			// Creation and device selection do not ask for user consent. A
			// backend failure here can recover without repeating a prompt.
			if ok && code == 2 && method != rd+"Start" {
				return nil, errPortalSessionLost
			}
			if !ok || !valid || code != 0 {
				return nil, fmt.Errorf("portal request %s declined (%d)", method, code)
			}
			return values, nil
		}
	}
}
func (p *portalClipboard) close() {
	p.cancel()
	p.bus.Close() // the portal closes all sessions owned by this private connection
	p.wg.Wait()
}

func (p *portalClipboard) listen() {
	defer p.wg.Done()
	defer p.cancel()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-p.bus.Context().Done():
			return
		case s := <-p.signals:
			if s == nil || p.ownerLost(s) {
				return
			}
			if s.Sender != p.owner {
				continue
			}
			if s.Name == "org.freedesktop.portal.Session.Closed" && s.Path == p.session {
				return
			}
			if s.Path != portalPath || len(s.Body) < 2 || s.Body[0] != p.session {
				continue
			}
			switch s.Name {
			case clip + "SelectionOwnerChanged":
				opts, ok := s.Body[1].(options)
				if !ok {
					continue
				}
				owned, _ := opts["session_is_owner"].Value().(bool)
				formats, _ := opts["mime_types"].Value().([]string)
				p.mu.Lock()
				p.obs = observation{revision: p.obs.revision + 1, owned: owned}
				p.formats = formats
				if owned {
					p.awaitingOwner = false
				} else if !p.awaitingOwner {
					p.selection = peerupdate.ClipboardValue{}
				}
				p.mu.Unlock()
			case clip + "SelectionTransfer":
				if len(s.Body) != 3 {
					continue
				}
				mime, ok := s.Body[1].(string)
				serial, valid := s.Body[2].(uint32)
				if !ok || !valid {
					continue
				}
				select {
				case p.slots <- struct{}{}:
					p.mu.Lock()
					var v peerupdate.ClipboardValue
					if p.obs.owned {
						v = p.selection
					}
					p.mu.Unlock()
					p.wg.Add(1)
					go func() {
						defer p.wg.Done()
						defer func() { <-p.slots }()
						ctx, cancel := context.WithTimeout(p.ctx, 12*time.Second)
						defer cancel()
						p.transfer(ctx, mime, serial, v)
					}()
				default:
					p.finishTransfer(serial, false)
				}
			}
		}
	}
}
func (p *portalClipboard) observe(ctx context.Context) (observation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.obs, ctx.Err()
}

const textMime = "text/plain;charset=utf-8"

func portalFormat(formats []string) string {
	if slices.Contains(formats, clipboardshelf.PrivateMIME) || slices.Contains(formats, clipboardshelf.RemoteMIME) {
		return ""
	}
	for _, mime := range []string{"image/png", textMime, "UTF8_STRING", "text/plain"} {
		if slices.Contains(formats, mime) {
			return mime
		}
	}
	return ""
}

// An active clipboard session can disappear before its Closed signal arrives.
func clipboardSessionCallError(method string, err error) error {
	if portalTransportError(err) {
		return fmt.Errorf("%w: %s transport interrupted", errPortalSessionLost, method)
	}
	if dbusErr, ok := errors.AsType[dbus.Error](err); ok &&
		dbusErr.Name == "org.freedesktop.DBus.Error.AccessDenied" &&
		len(dbusErr.Body) == 1 && dbusErr.Body[0] == "Invalid session" {
		return fmt.Errorf("%w: %s rejected the session", errPortalSessionLost, method)
	}
	return err
}

func (p *portalClipboard) pipe(ctx context.Context, method string, arg any) (*os.File, error) {
	var fd dbus.UnixFD
	if err := p.obj.CallWithContext(ctx, clip+method, 0, p.session, arg).Store(&fd); err != nil {
		return nil, clipboardSessionCallError(method, err)
	}
	if err := unix.SetNonblock(int(fd), true); err != nil {
		unix.Close(int(fd))
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "clipboard-pipe")
	deadline := time.Now().Add(10 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	if err := f.SetDeadline(deadline); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func (p *portalClipboard) read(ctx context.Context, revision uint64) (peerupdate.ClipboardValue, error) {
	var v peerupdate.ClipboardValue
	p.mu.Lock()
	mime := portalFormat(p.formats)
	unchanged := p.obs.revision == revision
	p.mu.Unlock()
	if !unchanged {
		return v, ErrChanged
	}
	if mime == "" {
		return v, ErrUnsupported
	}
	f, err := p.pipe(ctx, "SelectionRead", mime)
	if err != nil {
		return v, err
	}
	defer f.Close()
	stop := context.AfterFunc(ctx, func() { f.Close() })
	defer stop()
	limit := int64(peerupdate.MaxClipboardBytes)
	if mime == "image/png" {
		limit = peerupdate.MaxClipboardImageBytes
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return v, err
	}
	if int64(len(data)) > limit {
		return v, ErrTooLarge
	}
	p.mu.Lock()
	unchanged = p.obs.revision == revision
	p.mu.Unlock()
	if !unchanged {
		return v, ErrChanged
	}
	if mime == "image/png" {
		v.Format, v.Data = "png", data
	} else {
		v.Text = string(data)
	}
	return v, validateValue(v)
}
func (p *portalClipboard) write(ctx context.Context, revision uint64, v peerupdate.ClipboardValue) (observation, error) {
	if err := validateValue(v); err != nil {
		return observation{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.obs.revision != revision {
		return observation{}, ErrChanged
	}
	formats := []string{textMime, "text/plain", "UTF8_STRING"}
	if v.Format == "png" {
		formats = []string{"image/png"}
	}
	formats = append(formats, clipboardshelf.RemoteMIME)
	if err := p.obj.CallWithContext(ctx, clip+"SetSelection", 0, p.session, options{"mime_types": dbus.MakeVariant(formats)}).Err; err != nil {
		return observation{}, clipboardSessionCallError("SetSelection", err)
	}
	// Owner changes queued during SetSelection are consumed only after
	// we release the mutex. Until the portal confirms our ownership, an
	// earlier non-owner signal must not discard the newly published bytes.
	// Such a signal still stops serving data until ownership is confirmed.
	p.selection = v
	p.awaitingOwner = true
	p.obs = observation{revision: revision + 1, owned: true}
	return p.obs, nil
}
func (p *portalClipboard) transfer(ctx context.Context, mime string, serial uint32, v peerupdate.ClipboardValue) {
	success := false
	defer func() { p.finishTransfer(serial, success) }()
	valid := mime == clipboardshelf.RemoteMIME || (v.Format == "png" && mime == "image/png") || (v.Format == "" && slices.Contains([]string{textMime, "text/plain", "UTF8_STRING"}, mime))
	if v.ID == "" || !valid {
		return
	}
	f, err := p.pipe(ctx, "SelectionWrite", serial)
	if err != nil {
		if errors.Is(err, errPortalSessionLost) {
			p.cancel()
		}
		return
	}
	stop := context.AfterFunc(ctx, func() { f.Close() })
	defer stop()
	if mime == clipboardshelf.RemoteMIME {
		_, err = f.WriteString("1")
	} else if v.Format == "png" {
		_, err = f.Write(v.Data)
	} else {
		_, err = f.WriteString(v.Text)
	}
	closeErr := f.Close()
	success = err == nil && closeErr == nil
}

// The portal still needs the outcome if the data write has timed out.
func (p *portalClipboard) finishTransfer(serial uint32, success bool) {
	ctx, cancel := context.WithTimeout(p.ctx, time.Second)
	defer cancel()
	err := p.obj.CallWithContext(ctx, clip+"SelectionWriteDone", 0, p.session, serial, success).Err
	if errors.Is(clipboardSessionCallError("SelectionWriteDone", err), errPortalSessionLost) {
		p.cancel()
	}
}
