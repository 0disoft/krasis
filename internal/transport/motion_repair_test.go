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
		if err := c.record(fresh, now); err != nil {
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
