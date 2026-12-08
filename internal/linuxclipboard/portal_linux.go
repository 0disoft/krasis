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

// One permission prompt per peer selection. Closing or denying it requires an
// explicit off/on before another prompt; revocation closes the bus connection.
func RunWayland(ctx context.Context, dir, root string, report func(error)) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var peer string
	retire := func() {}
	defer func() { retire() }()
	for {
		selected := ""
		client, err := localapi.OpenClient(dir)
		if err == nil {
			query, cancel := context.WithTimeout(ctx, time.Second)
			status, e := client.Update(query, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "STATUS"})
			cancel()
			if e == nil && status.Code == "ok" {
				selected = status.Status.ClipboardPeer
			}
		}
		if selected != peer {
			retire()
			peer = selected
			retire = func() {}
			if peer != "" {
				retire = startPortalWorker(ctx, dir, root, peer, report)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func startPortalWorker(parent context.Context, dir, root, peer string, report func(error)) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := servePortal(ctx, dir, root, peer, report)
		if err != nil && ctx.Err() == nil && report != nil {
			report(err)
		}
	}()
	return func() { cancel(); <-done }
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

func servePortal(ctx context.Context, dir, root, peer string, report func(error)) error {
	p, err := openPortal(ctx, root, report)
	if err != nil {
		return err
	}
	defer p.close()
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
		}
		select {
		case <-p.ctx.Done():
			return errors.New("clipboard portal session closed")
		case <-timer.C:
		}
	}
}

func openPortal(ctx context.Context, root string, report func(error)) (*portalClipboard, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	lifetime, cancel := context.WithCancel(ctx)
	p := &portalClipboard{bus: bus, signals: make(chan *dbus.Signal, 64), ctx: lifetime, cancel: cancel, slots: make(chan struct{}, 4)}
	success := false
	defer func() {
		if !success {
			p.close()
		}
	}()
	if err = bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, desktop).Store(&p.owner); err != nil {
		return nil, err
	}
	p.obj = bus.Object(p.owner, portalPath)
	bus.Signal(p.signals)
	for _, iface := range []string{"org.freedesktop.portal.Request", "org.freedesktop.portal.Session", "org.freedesktop.portal.Clipboard"} {
		if err = bus.AddMatchSignalContext(ctx, dbus.WithMatchSender(p.owner), dbus.WithMatchInterface(iface)); err != nil {
			return nil, err
		}
	}
	setup, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	values, err := p.request(setup, rd+"CreateSession", options{"session_handle_token": dbus.MakeVariant("krasisclip")})
	if err != nil {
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
	values, err = p.startClipboardSession(setup, selectOptions)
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
func (p *portalClipboard) remoteDesktopVersion(ctx context.Context) (uint32, error) {
	var v dbus.Variant
	if err := p.obj.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, remoteDesktop, "version").Store(&v); err != nil {
		return 0, err
	}
	version, _ := v.Value().(uint32)
	return version, nil
}

func (p *portalClipboard) startClipboardSession(ctx context.Context, selectOptions options) (options, error) {
	if _, err := p.request(ctx, rd+"SelectDevices", selectOptions, p.session); err != nil {
		// Do not propagate a portal error that might quote the restore token.
		return nil, errors.New("could not request clipboard-only portal access")
	}
	if err := p.obj.CallWithContext(ctx, clip+"RequestClipboard", 0, p.session, options{}).Err; err != nil {
		return nil, errors.New("desktop portal did not accept clipboard-only access")
	}
	values, err := p.request(ctx, rd+"Start", nil, p.session, "")
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("clipboard permission timed out; desktop may not support clipboard-only approval")
		}
		return nil, errors.New("clipboard permission was cancelled, denied, or not available")
	}
	if enabled, _ := values["clipboard_enabled"].Value().(bool); !enabled {
		return nil, errors.New("clipboard permission was not granted")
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
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case s := <-p.signals:
			if s == nil {
				return nil, errors.New("portal disconnected")
			}
			if s.Sender != p.owner || s.Path != path || s.Name != "org.freedesktop.portal.Request.Response" || len(s.Body) != 2 {
				continue
			}
			code, ok := s.Body[0].(uint32)
			values, valid := s.Body[1].(options)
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
		case s := <-p.signals:
			if s == nil {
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
					go func() { defer p.wg.Done(); defer func() { <-p.slots }(); p.transfer(mime, serial, v) }()
				default:
					c, cancel := context.WithTimeout(p.ctx, time.Second)
					p.obj.CallWithContext(c, clip+"SelectionWriteDone", 0, p.session, serial, false)
					cancel()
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
	for _, mime := range []string{"image/png", textMime, "UTF8_STRING", "text/plain"} {
		if slices.Contains(formats, mime) {
			return mime
		}
	}
	return ""
}
func (p *portalClipboard) pipe(ctx context.Context, method string, arg any) (*os.File, error) {
	var fd dbus.UnixFD
	if err := p.obj.CallWithContext(ctx, clip+method, 0, p.session, arg).Store(&fd); err != nil {
		return nil, err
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
	if err := p.obj.CallWithContext(ctx, clip+"SetSelection", 0, p.session, options{"mime_types": dbus.MakeVariant(formats)}).Err; err != nil {
		return observation{}, err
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
func (p *portalClipboard) transfer(mime string, serial uint32, v peerupdate.ClipboardValue) {
	ctx, cancel := context.WithTimeout(p.ctx, 12*time.Second)
	defer cancel()
	success := false
	defer func() { p.obj.CallWithContext(ctx, clip+"SelectionWriteDone", 0, p.session, serial, success) }()
	if v.ID == "" || (v.Format == "png" && mime != "image/png") || (v.Format == "" && !slices.Contains([]string{textMime, "text/plain", "UTF8_STRING"}, mime)) {
		return
	}
	f, err := p.pipe(ctx, "SelectionWrite", serial)
	if err != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { f.Close() })
	defer stop()
	if v.Format == "png" {
		_, err = f.Write(v.Data)
	} else {
		_, err = f.WriteString(v.Text)
	}
	closeErr := f.Close()
	success = err == nil && closeErr == nil
}
