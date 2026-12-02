// Wayland clipboard access uses a compositor-approved, clipboard-only portal
// session. It requests neither input injection devices nor screen streams.
package linuxclipboard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

const desktop = "org.freedesktop.portal.Desktop"
const portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
const rd = "org.freedesktop.portal.RemoteDesktop."
const clip = "org.freedesktop.portal.Clipboard."

type options = map[string]dbus.Variant

// One permission prompt per peer selection. Closing or denying it requires an
// explicit off/on before another prompt; revocation closes the bus connection.
func RunWayland(ctx context.Context, dir string, report func(error)) {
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
				retire = startPortalWorker(ctx, dir, peer, report)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func startPortalWorker(parent context.Context, dir, peer string, report func(error)) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := servePortal(ctx, dir, peer)
		if err != nil && ctx.Err() == nil && report != nil {
			report(err)
		}
	}()
	return func() { cancel(); <-done }
}

type portalClipboard struct {
	bus       *dbus.Conn
	obj       dbus.BusObject
	session   dbus.ObjectPath
	signals   chan *dbus.Signal
	owner     string
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	obs       observation
	formats   []string
	selection peerupdate.ClipboardValue
	// Bound concurrent pipe writes from local paste clients.
	slots chan struct{}
	wg    sync.WaitGroup
}

func servePortal(ctx context.Context, dir, peer string) error {
	p, err := openPortal(ctx)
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

func openPortal(ctx context.Context) (*portalClipboard, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	lifetime, cancel := context.WithCancel(ctx)
	p := &portalClipboard{bus: bus, obj: bus.Object(desktop, portalPath), signals: make(chan *dbus.Signal, 64), ctx: lifetime, cancel: cancel, slots: make(chan struct{}, 4)}
	success := false
	defer func() {
		if !success {
			p.close()
		}
	}()
	if err = bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, desktop).Store(&p.owner); err != nil {
		return nil, err
	}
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
	if _, err = p.request(setup, rd+"SelectDevices", p.session, options{"types": dbus.MakeVariant(uint32(0))}); err != nil {
		return nil, err
	}
	if err = p.obj.CallWithContext(setup, clip+"RequestClipboard", 0, p.session, options{}).Err; err != nil {
		return nil, err
	}
	values, err = p.request(setup, rd+"Start", p.session, "", options{})
	if err != nil {
		return nil, err
	}
	if enabled, _ := values["clipboard_enabled"].Value().(bool); !enabled {
		return nil, errors.New("clipboard permission was not granted")
	}
	p.wg.Add(1)
	go p.listen()
	success = true
	return p, nil
}
func (p *portalClipboard) request(ctx context.Context, method string, args ...any) (options, error) {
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
				if !owned {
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
					v := p.selection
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
	p.selection = v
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
