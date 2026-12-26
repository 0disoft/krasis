package transport

import (
	"bytes"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestMotionEndExactOnce(t *testing.T) {
	s := rangeStream()
	last := motionSample(t, &s, 1, delta(4, 0))
	cmd := ControlCommand{Kind: ControlLeaseRevoke, SessionID: "s", Epoch: "e", LeaseID: "lease", Height: control.NormalizeEdgeHeight(400, 0, 1080)}
	proof, err := s.finalHeader(cmd)
	if err != nil {
		t.Fatal(err)
	}
	req := append([]byte{endTag, endRequest}, proof...)
	p := &MotionPause{c: &PeerConnection{inputIn: &s, entry: &entryConfirmation{receivedRange: extentOf(last.data)}}, end: &motionEnd{armed: make(chan ControlCommand, 1)}}
	for _, offset := range []int{2, 18, 26, 34, 42, 50, 2 + checkpointSize + 11} {
		if err = p.ArmReturn(cmd); err != nil {
			t.Fatal(err)
		}
		bad := bytes.Clone(req)
		bad[offset] ^= 1
		if _, err = p.readEnd(bad); err == nil {
			t.Fatal("accepted mismatched end", offset)
		}
	}
	if err = p.ArmReturn(cmd); err != nil {
		t.Fatal(err)
	}
	if err = p.ArmReturn(cmd); err == nil {
		t.Fatal("overwrote return")
	}
	f, err := p.readEnd(req)
	if err != nil || f.Kind != MessageMotionEnd || !bytes.Equal(f.Payload, append(proof, extentOf(last.data).endBytes(proof)...)) {
		t.Fatal("missing coverage", err)
	}
	if _, err = p.readEnd(req); err == nil {
		t.Fatal("duplicate release")
	}
	cmd.Epoch = "next"
	next, err := s.finalHeader(cmd)
	if err != nil || !bytes.Equal(extentOf(last.data).endBytes(next), make([]byte, 24)) {
		t.Fatal("old motion on empty entry", err)
	}
	if err = p.ArmReturn(cmd); err != nil {
		t.Fatal(err)
	}
	if _, err = p.readEnd(req); err == nil {
		t.Fatal("stale entry")
	}
}
