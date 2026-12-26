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
		reader.EnableMotionRanges(false, true, true, false)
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
		expected := tx
		down := motionSample(t, &tx, 3, control.InputAction{Kind: control.InputButtonDown, Code: 1})
		if err := writer.writer.WriteFrame(Frame{Kind: MessageControl, Payload: append([]byte{entryMarker, entryRequest}, down.data...)}); err != nil {
			t.Fatal(err)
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
		if e != nil || rx != expected {
			t.Fatal("range not committed", e)
		}
		probe, err := reader.ReadFrame()
		if err != nil || !IsClickProbe(probe) {
			t.Fatal("missing ordered probe", err)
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

func TestClickLegacyMotionPeer(t *testing.T) {
	opts := MotionOffer(true, true, true) & (SeparatePath | listenerMoves | dialerMoves)
	send, recv := opts.Directions(true)
	if !send || !recv || opts&ConfirmEveryClick != 0 {
		t.Fatal(opts)
	}
	out, in := rangeStream(), rangeStream()
	tx := entryConfirmation{every: opts&ConfirmEveryClick != 0}
	rx := entryConfirmation{v4: &in}
	probes := 0
	for i, kind := range []control.InputActionKind{control.InputButtonDown, control.InputButtonUp, control.InputButtonDown} {
		pkt := motionSample(t, &out, i+1, control.InputAction{Kind: kind, Code: 1})
		err := tx.beforeClick(t.Context(), pkt.data, func(probe Frame) error {
			probes++
			if _, err := rx.receive(&probe, strictCounters{}); err != nil || IsClickProbe(probe) {
				t.Fatal(err)
			}
			_, reply, err := EntryProbe(probe)
			if err != nil || len(reply.Payload) != len(pkt.data)+2 {
				t.Fatal(err)
			}
			if ok, e := tx.receive(&reply, strictCounters{}); !ok || e != nil {
				t.Fatal(e)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rx.receive(&Frame{Kind: MessageInput, Payload: pkt.data}, strictCounters{}); err != nil {
			t.Fatal(err)
		}
		if _, err := in.decode(pkt.data); err != nil {
			t.Fatal(err)
		}
	}
	if probes != 1 {
		t.Fatal(probes)
	}
}

func TestMotionCreditNegotiation(t *testing.T) {
	current := MotionOffer(true, true, true)
	older := SeparatePath | listenerMoves | dialerMoves | ConfirmEveryClick | IndependentRelease
	if current&older != older || current&AppliedMotionCredits == 0 {
		t.Fatal("missing v2.3 compatibility or v2.4 credits")
	}
	if current&MotionOffer(false, false, true)&AppliedMotionCredits != 0 {
		t.Fatal("unapproved replacement")
	}
	if current&MotionOffer(false, true, false)&AppliedMotionCredits == 0 {
		t.Fatal("one-way sender lost credit support")
	}
}
