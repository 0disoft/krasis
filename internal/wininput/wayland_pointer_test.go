package wininput

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

type pointerCommands struct{ bytes.Buffer }

func (*pointerCommands) Close() error { return nil }

func TestWaylandMouseLeaseAndReturn(t *testing.T) {
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeLeft, control.ScreenEdgeRight} {
		t.Run(string(edge), func(t *testing.T) {
			commands := &pointerCommands{}
			p := &WaylandPointer{input: commands, edge: edge, size: DisplayGeometry{Count: 1, Width: 1920, Height: 1080}, rearm: 32}
			detector, err := control.NewBoundaryDetector(control.BoundaryConfig{Edge: edge, ScreenWidth: 1920, RearmDistance: 32})
			if err != nil {
				t.Fatal(err)
			}
			b, err := control.NewBoundaryIntentEmitter(detector)
			if err != nil {
				t.Fatal(err)
			}
			sink := &recordingSourceSink{sent: make(chan control.InputAction, 8)}
			s := startSourceSession(t, 8, sink)
			send := func(line string) {
				t.Helper()
				m, err := parsePointerMessage(line)
				if err != nil {
					t.Fatal(err)
				}
				if err = p.observe(s, b, m); err != nil {
					t.Fatal(err)
				}
			}
			if !errors.Is(p.Activate(), ErrSourceSession) {
				t.Fatal("accepted without barrier")
			}
			send("edge 8 400")
			select {
			case intent := <-b.Intents():
				if intent.Edge != edge || intent.Height != control.NormalizeEdgeHeight(400, 0, 1080) {
					t.Fatal(intent)
				}
			default:
				t.Fatal("missing boundary intent")
			}
			send("key 47 1")
			send("move 9 -4") // before the grant
			if err := p.Activate(); err != nil {
				t.Fatal(err)
			}
			send("key 97 1")
			send("key 97 0")
			send("move 10 -3")
			send("button 1 1")
			send("button 1 1")
			send("button 1 0")
			send("wheel 0 -120")
			for _, want := range []control.InputAction{{Kind: control.InputKeyDown, Code: 0x1001d}, {Kind: control.InputKeyUp, Code: 0x1001d}, {Kind: control.InputPointerMove, DeltaX: 10, DeltaY: -3}, {Kind: control.InputButtonDown, Code: 1}, {Kind: control.InputButtonUp, Code: 1}, {Kind: control.InputWheel, DeltaY: -120}} {
				if got := receiveAction(t, sink.sent); got != want {
					t.Fatalf("got %+v, want %+v", got, want)
				}
			}
			p.DeactivateProfile(control.WithEdgeHeight(context.Background(), 65536))
			send("move 7 4")
			if commands.String() != "grant 8\nrelease 8 1079\n" || p.Active() {
				t.Fatal(commands.String())
			}
			send("edge 9 100")
			select {
			case <-b.Intents():
			default:
				t.Fatal("second crossing failed")
			}
			m := pointerMessage{kind: "edge", x: 10, y: 12}
			if !errors.Is(p.observe(s, b, m), ErrSourceSession) {
				t.Fatal("accepted overlapping activation")
			}
		})
	}
}
