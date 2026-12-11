package linuxclipboard

import (
	"bufio"
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

type portalFixture struct {
	conn               *dbus.Conn
	files              map[string]dbus.UnixFD
	onSelect           func(options) *dbus.Error
	onClipboardRequest func() *dbus.Error
	onSelectionRead    func() *dbus.Error
	onRequest          func(options)
	startResult        func() (uint32, options)
	onSetSelection     func() *dbus.Error
	selectionWrite     dbus.UnixFD
	writeDone          chan bool
}

const fixtureSession = dbus.ObjectPath("/org/freedesktop/portal/desktop/session/krasis/test")

func (f *portalFixture) reply(name string, values options) (dbus.ObjectPath, *dbus.Error) {
	return f.respond(name, 0, values)
}
func (f *portalFixture) respond(name string, code uint32, values options) (dbus.ObjectPath, *dbus.Error) {
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/krasis/" + name)
	if err := f.conn.Emit(path, "org.freedesktop.portal.Request.Response", code, values); err != nil {
		return "", dbus.MakeFailedError(err)
	}
	return path, nil
}
func (f *portalFixture) CreateSession(opts options) (dbus.ObjectPath, *dbus.Error) {
	if f.onRequest != nil {
		f.onRequest(opts)
	}
	return f.reply("create", options{"session_handle": dbus.MakeVariant(string(fixtureSession))})
}
func (f *portalFixture) SelectDevices(path dbus.ObjectPath, opts options) (dbus.ObjectPath, *dbus.Error) {
	if f.onRequest != nil {
		f.onRequest(opts)
	}
	if path != fixtureSession || opts["types"].Value() != uint32(0) {
		return "", dbus.NewError("org.test.Invalid", nil)
	}
	if f.onSelect != nil {
		if err := f.onSelect(opts); err != nil {
			return "", err
		}
	}
	return f.reply("select", options{})
}
func (f *portalFixture) Start(path dbus.ObjectPath, parent string, opts options) (dbus.ObjectPath, *dbus.Error) {
	if f.onRequest != nil {
		f.onRequest(opts)
	}
	if f.startResult != nil {
		code, values := f.startResult()
		return f.respond("start", code, values)
	}
	return f.reply("start", clipboardGrant(""))
}
func (f *portalFixture) RequestClipboard(path dbus.ObjectPath, opts options) *dbus.Error {
	if f.onClipboardRequest != nil {
		return f.onClipboardRequest()
	}
	return nil
}
func (f *portalFixture) SelectionRead(path dbus.ObjectPath, mime string) (dbus.UnixFD, *dbus.Error) {
	if f.onSelectionRead != nil {
		if err := f.onSelectionRead(); err != nil {
			return -1, err
		}
	}
	fd, ok := f.files[mime]
	if !ok {
		return -1, dbus.NewError("org.test.Invalid", nil)
	}
	return fd, nil
}

// A private session bus exercises actual D-Bus variants, signal order and fd
// passing. It cannot contact the user's desktop or read its clipboard.
func newPortalFixture(t *testing.T, version uint32, f *portalFixture) context.Context {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("private D-Bus unavailable")
	}
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(stop)
	config := filepath.Join(t.TempDir(), "test-bus.conf")
	if err := os.WriteFile(config, []byte(`<busconfig>
  <type>session</type>
  <listen>unix:tmpdir=/tmp</listen>
  <policy context="default">
    <allow send_destination="*"/>
    <allow receive_sender="*"/>
    <allow own="*"/>
  </policy>
</busconfig>`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, daemon, "--config-file="+config, "--nofork", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop(); _ = cmd.Wait() })
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", address[:len(address)-1])
	publishPortalFixture(t, version, f)
	return ctx
}

func publishPortalFixture(t *testing.T, version uint32, f *portalFixture) {
	t.Helper()
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Close() })
	if _, err = bus.RequestName(desktop, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	f.conn = bus
	for _, iface := range []string{remoteDesktop, "org.freedesktop.portal.Clipboard"} {
		if err = bus.Export(f, portalPath, iface); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = prop.Export(bus, portalPath, prop.Map{
		remoteDesktop: {"version": &prop.Prop{Value: version}},
	}); err != nil {
		t.Fatal(err)
	}
}

func clipboardGrant(token string) options {
	values := options{"clipboard_enabled": dbus.MakeVariant(true), "devices": dbus.MakeVariant(uint32(0))}
	if token != "" {
		values["restore_token"] = dbus.MakeVariant(token)
	}
	return values
}

func TestPortalClipboardSelection(t *testing.T) {
	f := &portalFixture{files: map[string]dbus.UnixFD{}}
	ctx := newPortalFixture(t, 2, f)
	bus := f.conn
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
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
	p, err := openPortal(ctx, privateTokenRoot(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	observeOffer := func(formats ...string) (observation, observation) {
		t.Helper()
		before, _ := p.observe(ctx)
		if err = bus.Emit(portalPath, clip+"SelectionOwnerChanged", fixtureSession, options{"mime_types": dbus.MakeVariant(formats), "session_is_owner": dbus.MakeVariant(false)}); err != nil {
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
		return before, current
	}
	for mime, want := range samples {
		_, private := observeOffer(mime, clipboardshelf.PrivateMIME)
		if _, err := p.read(ctx, private.revision); err != ErrUnsupported {
			t.Fatal("the clipboard share reader accepted a private offer", err)
		}
		before, current := observeOffer(mime)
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

func privateTokenRoot(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Krasis")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

const testRestoreOne = "11111111-1111-4111-8111-111111111111"
const testRestoreTwo = "22222222-2222-4222-8222-222222222222"

func TestPortalClipboardRestoresAndRotatesAcrossConnections(t *testing.T) {
	type reply struct {
		code   uint32
		values options
	}
	starts := make(chan reply, 1)
	selected := make(chan options, 1)
	f := &portalFixture{
		onSelect:    func(opts options) *dbus.Error { selected <- opts; return nil },
		startResult: func() (uint32, options) { result := <-starts; return result.code, result.values },
	}
	ctx := newPortalFixture(t, 2, f)
	root := privateTokenRoot(t)
	file := filepath.Join(root, clipboardRestoreFile)
	for _, tc := range []struct {
		name, sent, granted, saved string
		deny                       bool
	}{
		{name: "initial approval", granted: testRestoreOne, saved: testRestoreOne},
		{name: "replacement agent", sent: testRestoreOne, granted: testRestoreTwo, saved: testRestoreTwo},
		{name: "portal declines restored permission", sent: testRestoreTwo, deny: true},
		{name: "new approval without persistence"},
		{name: "portal emits invalid replacement", granted: "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := reply{values: clipboardGrant(tc.granted)}
			if tc.deny {
				result = reply{code: 1, values: options{}}
			}
			starts <- result
			p, err := openPortal(ctx, root, nil, nil)
			if tc.deny == (err == nil) {
				t.Fatalf("unexpected portal outcome: %v", err)
			}
			if p != nil {
				p.close()
			}
			opts := <-selected
			sent, _ := opts["restore_token"].Value().(string)
			if opts["persist_mode"].Value() != uint32(2) || opts["types"].Value() != uint32(0) || sent != tc.sent {
				t.Fatal("unexpected persistence or device options")
			}
			data, err := os.ReadFile(file)
			if tc.saved == "" {
				if !os.IsNotExist(err) {
					t.Fatal("unapproved, invalid, or consumed token remained on disk")
				}
				return
			}
			if err != nil || string(data) != tc.saved {
				t.Fatal("portal did not persist the latest token", err)
			}
			info, err := os.Stat(file)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatal("token file is not owner-only", err)
			}
		})
	}
}

func TestPortalClipboardRejectsBroaderGrant(t *testing.T) {
	for _, kind := range []string{"devices", "streams", "malformed devices", "malformed streams", "clipboard not allowed"} {
		t.Run(kind, func(t *testing.T) {
			values := clipboardGrant(testRestoreOne)
			switch kind {
			case "devices":
				values["devices"] = dbus.MakeVariant(uint32(3))
			case "streams":
				values["streams"] = dbus.MakeVariant([]struct {
					ID    uint32
					Props options
				}{{23, options{}}})
			case "malformed devices":
				values["devices"] = dbus.MakeVariant("0")
			case "malformed streams":
				values["streams"] = dbus.MakeVariant([]string{})
			case "clipboard not allowed":
				values["clipboard_enabled"] = dbus.MakeVariant(false)
			}
			ctx := newPortalFixture(t, 2, &portalFixture{startResult: func() (uint32, options) { return 0, values }})
			root := privateTokenRoot(t)
			p, err := openPortal(ctx, root, nil, nil)
			if p != nil || err == nil {
				t.Fatal("unexpected grant accepted")
			}
			if _, err := os.Stat(filepath.Join(root, clipboardRestoreFile)); !os.IsNotExist(err) {
				t.Fatal("unexpected grant persisted", err)
			}
		})
	}
}

func TestPortalClipboardOldVersionDoesNotUsePersistence(t *testing.T) {
	selected := make(chan options, 1)
	ctx := newPortalFixture(t, 1, &portalFixture{
		onSelect:    func(opts options) *dbus.Error { selected <- opts; return nil },
		startResult: func() (uint32, options) { return 0, clipboardGrant(testRestoreTwo) },
	})
	root := privateTokenRoot(t)
	file := filepath.Join(root, clipboardRestoreFile)
	if err := os.WriteFile(file, []byte(testRestoreOne), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := openPortal(ctx, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.close()
	if opts := <-selected; len(opts) != 2 || opts["types"].Value() != uint32(0) || opts["handle_token"].Value() == nil {
		t.Fatal("old portal received persistence options")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != testRestoreOne {
		t.Fatal("old portal modified saved permission", err)
	}
}

func TestClipboardPortalRedactsTokenWhenSelectionFails(t *testing.T) {
	ctx := newPortalFixture(t, 2, &portalFixture{
		onSelect: func(opts options) *dbus.Error {
			return dbus.NewError("org.test.SelectError", []any{opts["restore_token"].Value()})
		},
	})
	root := privateTokenRoot(t)
	file := filepath.Join(root, clipboardRestoreFile)
	if err := os.WriteFile(file, []byte(testRestoreOne), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := openPortal(ctx, root, nil, nil); p != nil || err == nil || strings.Contains(err.Error(), testRestoreOne) {
		t.Fatal("session misreported or leaked a token")
	}
}

func TestPortalClipboardCanWorkWithoutPrivatePersistenceStorage(t *testing.T) {
	selected := make(chan options, 1)
	ctx := newPortalFixture(t, 2, &portalFixture{
		onSelect: func(opts options) *dbus.Error { selected <- opts; return nil },
		startResult: func() (uint32, options) {
			values := clipboardGrant("")
			values["streams"] = dbus.MakeVariant([]struct {
				ID    uint32
				Props options
			}{})
			return 0, values
		},
	})
	root := privateTokenRoot(t)
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	var warnings []error
	p, err := openPortal(ctx, root, func(err error) { warnings = append(warnings, err) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.close()
	if opts := <-selected; len(opts) != 2 || opts["types"].Value() != uint32(0) || opts["handle_token"].Value() == nil {
		t.Fatal("requested persistence without a secure token directory")
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0].Error(), "private storage unavailable") {
		t.Fatal("missing persistence notification")
	}
	if _, err := os.Stat(filepath.Join(root, clipboardRestoreFile)); !os.IsNotExist(err) {
		t.Fatal("unexpected persisted credential", err)
	}
}

func TestPortalClipboardRequestsUseDistinctHandles(t *testing.T) {
	tokens := make(chan string, 3)
	f := &portalFixture{onRequest: func(opts options) {
		token, _ := opts["handle_token"].Value().(string)
		tokens <- token
	}}
	ctx := newPortalFixture(t, 2, f)
	p, err := openPortal(ctx, privateTokenRoot(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	seen := map[string]bool{}
	for _, method := range []string{"CreateSession", "SelectDevices", "Start"} {
		select {
		case token := <-tokens:
			if token == "" || seen[token] || !dbus.ObjectPath("/request/"+token).IsValid() {
				t.Fatalf("%s did not receive a distinct request path element", method)
			}
			seen[token] = true
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
