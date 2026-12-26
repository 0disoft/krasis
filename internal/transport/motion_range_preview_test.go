//go:build workspace_preview

package transport

import (
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

func TestMotionRangeDirections(t *testing.T) {
	for _, listener := range []bool{false, true} {
		local := MotionOffer(listener, true, false)
		for _, tc := range []struct{ approved, readback, enabled bool }{
			{false, false, false}, {false, true, false}, {true, false, false}, {true, true, true},
		} {
			opts := local & MotionOffer(!listener, tc.approved, tc.readback)
			tx, rx := opts.Directions(listener)
			otherTx, otherRx := opts.Directions(!listener)
			if tx != tc.enabled || rx || otherTx || otherRx != tx {
				t.Fatal(listener, tc, opts)
			}
		}
	}
}

func TestMotionRangeWireBarrier(t *testing.T) {
	for _, block := range []bool{false, true} {
		fixture := newTLSFixture(t)
		pair := func() (*PeerConnection, *PeerConnection) {
			a, b := openTLSPair(t, mustServerTLSConfig(t, fixture.serverIdentity, fixture.roots), mustClientTLSConfig(t, fixture.clientIdentity, fixture.roots, fixture.serverName))
			server, client, err1, err2 := authenticateConnectionPair(t, a, b)
			if err1 != nil || err2 != nil {
				t.Fatal(err1, err2)
			}
			t.Cleanup(func() { server.Close(); client.Close() })
			if e := a.SetDeadline(time.Now().Add(FrameWriteTimeout)); e != nil {
				t.Fatal(e)
			}
			return server, client
		}
		reader, writer := pair()
		motion, source := pair()
		initial := rangeStream()
		rx, tx := initial, initial
		reader.inputIn = &rx
		reader.motion = motion
		reader.EnableMotionRanges(false, true)
		first := motionSample(t, &tx, 1, delta(100, 0))
		last := motionSample(t, &tx, 2, delta(-5, 0))
		// Two reliable markers, only one movement record. A control frame
		// in place of the second marker must cancel the entire range.
		marker := Frame{Kind: MessageInput, Payload: []byte{4}}
		if e := writer.writer.WriteFrame(marker); e != nil {
			t.Fatal(e)
		}
		if block {
			marker = Frame{Kind: MessageHeartbeat, Payload: []byte{1}}
		}
		if e := writer.writer.WriteFrame(marker); e != nil {
			t.Fatal(e)
		}
		if e := source.writer.WriteFrame(Frame{Kind: MessageInput, Payload: packMotion([]motionPacket{first, last})}); e != nil {
			t.Fatal(e)
		}
		f, e := reader.ReadFrame()
		if block {
			if e == nil || rx != initial {
				t.Fatal("consumed barrier or advanced range")
			}
			continue
		}
		if e != nil || rx != tx {
			t.Fatal("range not committed", e)
		}
		rect := control.MonitorRect{Width: 20, Height: 10}
		path, e := MotionPath(f, rect)
		if e != nil {
			t.Fatal(e)
		}
		x, y, ok := path.Target(rect, 3, 3)
		if !ok || x != 14 || y != 3 {
			t.Fatal(x, y)
		}
	}
}
