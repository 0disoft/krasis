package linuxclipboard

import (
	"bufio"
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type portalFixture struct {
	conn  *dbus.Conn
	files map[string]dbus.UnixFD
}

const fixtureSession = dbus.ObjectPath("/org/freedesktop/portal/desktop/session/krasis/test")

func (f *portalFixture) reply(name string, values options) (dbus.ObjectPath, *dbus.Error) {
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/krasis/" + name)
	if err := f.conn.Emit(path, "org.freedesktop.portal.Request.Response", uint32(0), values); err != nil {
		return "", dbus.MakeFailedError(err)
	}
	return path, nil
}
func (f *portalFixture) CreateSession(opts options) (dbus.ObjectPath, *dbus.Error) {
	return f.reply("create", options{"session_handle": dbus.MakeVariant(string(fixtureSession))})
}
func (f *portalFixture) SelectDevices(path dbus.ObjectPath, opts options) (dbus.ObjectPath, *dbus.Error) {
	if path != fixtureSession || opts["types"].Value() != uint32(0) {
		return "", dbus.NewError("org.test.Invalid", nil)
	}
	return f.reply("select", options{})
}
func (f *portalFixture) Start(path dbus.ObjectPath, parent string, opts options) (dbus.ObjectPath, *dbus.Error) {
	return f.reply("start", options{"clipboard_enabled": dbus.MakeVariant(true)})
}
func (f *portalFixture) RequestClipboard(path dbus.ObjectPath, opts options) *dbus.Error { return nil }
func (f *portalFixture) SelectionRead(path dbus.ObjectPath, mime string) (dbus.UnixFD, *dbus.Error) {
	fd, ok := f.files[mime]
	if !ok {
		return -1, dbus.NewError("org.test.Invalid", nil)
	}
	return fd, nil
}

// A private session bus exercises actual D-Bus variants, signal order and fd
// passing. It cannot contact the user's desktop or read its clipboard.
func TestPortalClipboardSelection(t *testing.T) {
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("private D-Bus unavailable")
	}
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, daemon, "--session", "--nofork", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stop(); cmd.Wait() }()
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", address[:len(address)-1])
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	if _, err = bus.RequestName(desktop, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	var pngBytes bytes.Buffer
	if err = png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	f := &portalFixture{bus, map[string]dbus.UnixFD{}}
	samples := map[string][]byte{textMime: []byte("두 노트북"), "image/png": pngBytes.Bytes()}
	for mime, b := range samples {
		// Portal transfers use pipes so that budgets and cancellation can stop I/O.
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if _, err = w.Write(b); err != nil {
			t.Fatal(err)
		}
		w.Close()
		f.files[mime] = dbus.UnixFD(r.Fd())
	}
	for _, iface := range []string{"org.freedesktop.portal.RemoteDesktop", "org.freedesktop.portal.Clipboard"} {
		if err = bus.Export(f, portalPath, iface); err != nil {
			t.Fatal(err)
		}
	}
	p, err := openPortal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for mime, want := range samples {
		before, _ := p.observe(ctx)
		if err = bus.Emit(portalPath, clip+"SelectionOwnerChanged", fixtureSession, options{"mime_types": dbus.MakeVariant([]string{mime}), "session_is_owner": dbus.MakeVariant(false)}); err != nil {
			t.Fatal(err)
		}
		current := before
		for current.revision == before.revision {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond):
			}
			current, _ = p.observe(ctx)
		}
		v, err := p.read(ctx, current.revision)
		if err != nil {
			t.Fatal(err)
		}
		if mime == textMime && v.Text != string(want) || mime == "image/png" && (v.Format != "png" || !bytes.Equal(v.Data, want)) {
			t.Fatal("clipboard payload changed")
		}
		if _, err = p.read(ctx, before.revision); err != ErrChanged {
			t.Fatal("stale selection accepted", err)
		}
	}
}
