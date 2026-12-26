package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

func TestMotionRepairGeneration(t *testing.T) {
	for _, count := range []int{1, 2, motionWindow} {
		tx, rx := rangeStream(), rangeStream()
		prior := motionSample(t, &tx, 1, delta(2, 1))
		if _, _, err := rx.unpackMotion(prior.data); err != nil {
			t.Fatal(err)
		}
		var packets []motionPacket
		for i := range count {
			packets = append(packets, motionSample(t, &tx, i+2, delta(2, 1)))
		}
		old := packMotion(packets)
		fresh := bytes.Clone(old)
		binary.BigEndian.PutUint64(fresh[25:], 2)
		rx.path = 2
		before := rx
		if _, _, err := rx.unpackMotion(old); err == nil || rx != before {
			t.Fatal("accepted stale move", count)
		}
		if _, n, err := rx.unpackMotion(fresh); err != nil || n != count {
			t.Fatal("new path", count, n, err)
		}
		applied := rx
		if _, _, err := rx.unpackMotion(old); err == nil || rx != applied {
			t.Fatal("replayed prior path", count)
		}

		c := newMotionCredits()
		now := time.Now()
		if err := c.record(fresh, now, false); err != nil {
			t.Fatal(err)
		}
		if c.accept(creditFrame(t, motionResult(old), true), now) == nil || c.confirmed != 0 || c.size != 1 {
			t.Fatal("stale credit")
		}
		if err := c.accept(creditFrame(t, motionResult(fresh), true), now); err != nil || c.confirmed != rx.position || c.size != 0 {
			t.Fatal("new credit", err)
		}

		press := motionSample(t, &tx, count+2, control.InputAction{Kind: control.InputButtonDown, Code: 1})
		if _, err := rx.decode(press.data); err == nil || rx != applied {
			t.Fatal("stale click")
		}
		binary.BigEndian.PutUint64(press.data[25:], 2)
		if _, err := rx.decode(press.data); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.sendBase(1); err == nil {
			t.Fatal("replaced during drag")
		}
	}
}

func TestMotionRepairCheckpoint(t *testing.T) {
	tx, rx := rangeStream(), rangeStream()
	stream := control.InputStream{SessionID: "s", Epoch: "e", NextSequence: 1}
	lost := motionSample(t, &tx, 1, delta(5, 0))
	from, err := tx.sendBase(0)
	if err != nil {
		t.Fatal(err)
	}
	to, err := rx.receiveBase(stream, 0)
	if err != nil || !bytes.Equal(from.checkpoint(2), to.checkpoint(2)) {
		t.Fatal("first movement", err)
	}
	if _, _, err := rx.unpackMotion(lost.data); err != nil {
		t.Fatal(err)
	}
	if _, err := rx.receiveBase(stream, 1); err == nil {
		t.Fatal("dispatch behind")
	}
	stream.NextSequence++
	if _, err := rx.receiveBase(stream, 0); err == nil {
		t.Fatal("application unknown")
	}
	if _, err := tx.sendBase(1); err == nil {
		t.Fatal("no lost marker")
	}
	to, err = rx.receiveBase(stream, 1)
	if err != nil {
		t.Fatal(err)
	}
	motionSample(t, &tx, 2, delta(1, 1))
	motionSample(t, &tx, 3, control.InputAction{Kind: control.InputWheel, DeltaY: 1})
	from, err = tx.sendBase(1)
	if err == nil && bytes.Equal(from.checkpoint(2), to.checkpoint(2)) {
		t.Fatal("unconfirmed wheel")
	}
	if bytes.Equal(to.checkpoint(2), to.checkpoint(3)) {
		t.Fatal("reused generation")
	}
}

func TestMotionRepairOnlyOnDisconnect(t *testing.T) {
	for _, err := range []error{io.EOF, io.ErrUnexpectedEOF, net.ErrClosed} {
		if !motionDisconnected(err) {
			t.Fatal(err)
		}
	}
	for _, err := range []error{ErrInvalidFrame, ErrPeerAuthentication, errors.New("invalid record"), &net.OpError{Op: "read", Err: context.DeadlineExceeded}} {
		if motionDisconnected(err) {
			t.Fatal(err)
		}
	}
}

func TestMotionRepairCumulativeSuffix(t *testing.T) {
	for _, barrier := range []bool{true, false} {
		tx, rx := rangeStream(), rangeStream()
		first := motionSample(t, &tx, 1, delta(1, 2))
		if _, _, e := rx.unpackMotion(first.data); e != nil {
			t.Fatal(e)
		}
		c := newMotionCredits()
		now := time.Now()
		c.head = motionSlots - 1
		var moves []motionPacket
		for i, dx := range []int32{1000, -5, 7, -2000, 4, -2} {
			moves = append(moves, motionSample(t, &tx, i+2, delta(dx, 1)))
		}
		for i, batch := range [][]motionPacket{moves[:2], moves[2:3], moves[3:]} {
			if err := c.record(packMotion(batch), now, i == 0 || i == 1 && barrier); err != nil {
				t.Fatal(err)
			}
		}
		old := c.pending[c.head]
		if e := c.repack(rx, 2, now); e != nil {
			t.Fatal(e)
		}
		want := 1
		if barrier {
			want = 2
		}
		if c.size != want {
			t.Fatal(c.size)
		}
		rx.path = 2
		if _, _, err := rx.unpackMotion(old.data); err == nil {
			t.Fatal("old path applied")
		}
		if c.accept(creditFrame(t, old.result, true), now) == nil {
			t.Fatal("old credit")
		}
		for c.size > 0 {
			m := c.pending[c.head]
			expected := packMotion(moves[m.result.First-2 : m.result.Last-1])
			binary.BigEndian.PutUint64(expected[25:], 2)
			if !bytes.Equal(m.data, expected) {
				t.Fatal("lost reversal or wrong header")
			}
			if _, _, err := rx.unpackMotion(m.data); err != nil {
				t.Fatal(err)
			}
			if e := c.accept(creditFrame(t, m.result, true), now); e != nil {
				t.Fatal(e)
			}
		}
		if rx.position != 7 || c.confirmed != 7 {
			t.Fatal(rx.position, c.confirmed)
		}
	}
}
