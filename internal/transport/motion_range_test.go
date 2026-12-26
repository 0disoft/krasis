package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func rangeStream() inputV4Stream {
	id := func(x string) string { return v1.SeedID("range", x) }
	return inputV4Stream{binding: v1.Binding{Workspace: id("work"), Source: id("source"), Target: id("target"), Revision: 3, Term: 4, Lease: id("lease"), Route: id("route"), Grant: 1}}
}
func motionSample(t *testing.T, s *inputV4Stream, i int, action control.InputAction) motionPacket {
	t.Helper()
	data, e := EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: uint64(i)}, action)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := s.encode(data)
	if e != nil {
		t.Fatal(e)
	}
	return motionPacket{data: raw}
}
func delta(dx, dy int32) control.InputAction {
	return control.InputAction{Kind: control.InputPointerMove, DeltaX: dx, DeltaY: dy}
}

func TestMotionRangeMatchesSequentialClamping(t *testing.T) {
	for _, width := range []int32{1, 2, 3, 7, 41, 1920} {
		rect := control.MonitorRect{Left: -width, Top: 2, Width: width, Height: 11}
		for _, n := range []int{2, 3, 8, motionWindow} {
			tx, rx := rangeStream(), rangeStream()
			var packets []motionPacket
			var actions []control.InputAction
			for i := 0; i < n; i++ {
				a := []control.InputAction{delta(5000, -300), delta(-3, 4), delta(-5000, 300), delta(1, -5)}[i%4]
				packets = append(packets, motionSample(t, &tx, i+1, a))
				actions = append(actions, a)
			}
			f, count, err := rx.unpackMotion(packMotion(packets))
			if err != nil || count != n || tx != rx {
				t.Fatal(n, count, err)
			}
			path, err := MotionPath(f, rect)
			if width < 3 {
				if err == nil || path.Count() != 0 {
					t.Fatal("accepted invalid monitor", width)
				}
				continue
			}
			if err != nil || path.Count() != n || path.Envelope(0).Sequence != 1 || path.Envelope(n-1).Sequence != uint64(n) {
				t.Fatal(n, err)
			}
			for x := rect.Left; x < 0; x++ {
				for y := rect.Top; y < rect.Top+rect.Height; y++ {
					wantX, wantY := x, y
					for _, a := range actions {
						wantX = max(rect.Left, min(-1, wantX+a.DeltaX))
						wantY = max(rect.Top, min(rect.Top+rect.Height-1, wantY+a.DeltaY))
					}
					ax, ay, ok := path.Target(rect, x, y)
					if !ok || ax != wantX || ay != wantY {
						t.Fatal(width, n, x, y, ax, ay, wantX, wantY)
					}
				}
			}
			if _, _, e := rx.unpackMotion(packets[0].data); e == nil {
				t.Fatal("late replay")
			}
			key := motionSample(t, &tx, n+1, control.InputAction{Kind: control.InputKeyDown, Code: 30})
			if _, e := rx.decode(key.data); e != nil || rx != tx {
				t.Fatal("next event", e)
			}
		}
	}
}

func TestMotionRangeRejectsWrongBase(t *testing.T) {
	tx := rangeStream()
	a := motionSample(t, &tx, 1, delta(2, 0))
	b := motionSample(t, &tx, 2, delta(-1, 0))
	good := packMotion([]motionPacket{a, b})
	before := rangeStream()
	check := func(data []byte) {
		rx := before
		if _, _, e := rx.unpackMotion(data); e == nil || rx != before {
			t.Fatal("accepted bad coverage or advanced counters")
		}
	}
	check(b.data)
	for i := range inputV4Header {
		bad := bytes.Clone(good)
		bad[i] ^= 1
		check(bad)
	}
	check(good[:len(good)-1])
	check(append(bytes.Clone(good), make([]byte, 8*motionWindow)...))
	bad := bytes.Clone(good)
	clear(bad[len(bad)-8:])
	check(bad)
	bad = bytes.Clone(good)
	binary.BigEndian.PutUint64(bad[inputV4Header+4:], 1)
	check(bad)
	for _, barrier := range []control.InputAction{{Kind: control.InputButtonDown, Code: 1}, {Kind: control.InputWheel, DeltaY: 1}, {Kind: control.InputKeyDown, Code: 30}} {
		s := rangeStream()
		first := motionSample(t, &s, 1, delta(1, 0))
		motionSample(t, &s, 2, barrier)
		last := motionSample(t, &s, 3, delta(1, 0))
		check(packMotion([]motionPacket{first, last}))
	}
}

func TestMotionRangeWriterDoesNotCrossBarrier(t *testing.T) {
	w := motionWriter{queue: make(chan motionPacket, 8), done: make(chan struct{}), stop: make(chan struct{})}
	tx, rx := rangeStream(), rangeStream()
	for i := 1; i <= 5; i++ {
		if i == 3 {
			w.contiguous = false
		}
		if err := w.offer(t.Context(), motionSample(t, &tx, i, delta(1, 0)).data, i == 1); err != nil {
			t.Fatal(err)
		}
	}
	var sizes []int
	w.run(func(data []byte) error {
		_, n, e := rx.unpackMotion(data)
		if e != nil {
			t.Fatal(e)
		}
		sizes = append(sizes, n)
		if len(w.queue) == 0 {
			return context.Canceled
		}
		return nil
	})
	if len(sizes) != 2 || sizes[0] != 2 || sizes[1] != 3 || rx != tx {
		t.Fatal(sizes)
	}
}
