package inputworker

import (
	"encoding/binary"
	"io"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/peer"
)

const sourcePacketSize = 64

// A successful optional request with no usable snapshot grants no cursor show.
const sourceCursorUnavailable byte = 2
const (
	sourceCommand byte = iota + 1
	sourceReply
	sourceBoundary
	sourceAction
	sourceReturn
	sourceRetired
)
const (
	sourceStart byte = iota + 1
	sourceAdmit
	sourceActivate
	sourceDeactivate
	sourceHeartbeat
	sourceStop
	sourceCursorPrepare
	sourceCursorShow
	sourceCursorRestore
	sourceBoundaryAck
)

// Private, authenticated local stream only. Idle observations carry pointer
// motion, never PIN keys. Actions require the exact active capture generation.
type sourcePacket struct {
	kind, op, status byte
	sequence         uint64
	binding          Binding
	reply            uint64
	action           control.InputAction
	x                int32
	height           control.EdgeHeight
	vertical         bool // Axis selection only on the authenticated source-start command.
	decision         peer.BoundaryAdmissionDecision
	pressedEvidence  byte
	timing           [3]byte               // Activation or heartbeat reply; fixed operation-specific buckets.
	capture          handoff.CaptureNative // Only an activation reply; never input or authority.
	captureExact     handoff.CaptureNativeExact
	captureIPC       *sourceActivationTrace // Only activation; never input or authority.
}

func (p sourcePacket) valid() bool {
	if p.vertical && (p.kind != sourceCommand || p.op != sourceStart) {
		return false
	}
	if !p.height.Valid() || p.height != 0 && p.kind != sourceBoundary && !(p.kind == sourceCommand && p.op == sourceDeactivate) {
		return false
	}
	if p.captureIPC != nil && (p.op != sourceActivate || p.kind != sourceReply && p.kind != sourceCommand) {
		return false
	}
	if p.sequence == 0 || p.binding == (Binding{}) || p.status > 1 &&
		!(p.status == sourceCursorUnavailable && p.kind == sourceReply && p.op == sourceCursorPrepare) {
		return false
	}
	if !p.capture.Valid() || p.capture != (handoff.CaptureNative{}) && (p.kind != sourceReply || p.op != sourceActivate) {
		return false
	}
	if !p.captureExact.Valid() || p.captureExact != (handoff.CaptureNativeExact{}) && (p.kind != sourceReply || p.op != sourceActivate) {
		return false
	}
	if p.pressedEvidence != 0 && (p.pressedEvidence > 3 || p.kind != sourceReply || p.op != sourceAdmit || p.status != 0 || p.decision != peer.BoundaryAdmissionBlockedPressedInput) {
		return false
	}
	if p.timing != ([3]byte{}) && (p.kind != sourceReply || p.op != sourceActivate && p.op != sourceHeartbeat) {
		return false
	}
	if p.op != sourceHeartbeat && p.timing[0] != 0 { // Activation has no reader measurement.
		return false
	}
	for _, bucket := range p.timing {
		if bucket > 5 {
			return false
		}
	}
	switch p.kind {
	case sourceCommand:
		return p.op >= sourceStart && p.op <= sourceBoundaryAck && p.status == 0 && (((p.op == sourceCursorShow || p.op == sourceBoundaryAck) && p.reply != 0) || (p.op != sourceCursorShow && p.op != sourceBoundaryAck && p.reply == 0)) && p.action == (control.InputAction{}) && p.x == 0 && p.decision == 0
	case sourceReply:
		return p.op >= sourceStart && p.op <= sourceBoundaryAck && p.reply != 0 && p.action == (control.InputAction{}) && p.x == 0 && (p.op == sourceAdmit && p.decision.Valid() || p.decision == 0)
	case sourceBoundary:
		return p.op == 0 && p.status == 0 && (p.reply == 0 || p.reply == p.sequence) && p.decision == 0 && p.action.Kind == control.InputPointerMove && p.action.Validate() == nil
	case sourceAction:
		return p.op == 0 && p.status == 0 && p.reply != 0 && p.x == 0 && p.decision == 0 && p.action.Validate() == nil
	case sourceReturn:
		return p.op == 0 && p.status == 0 && p.reply != 0 && p.action == (control.InputAction{}) && p.x == 0 && p.decision == 0
	case sourceRetired:
		return (p.op == 0 || p.op == 1 && p.status == 0) && p.reply == 0 && p.action == (control.InputAction{}) && p.x == 0 && p.decision == 0
	}
	return false
}

func encodeSourcePacket(p sourcePacket) ([sourcePacketSize]byte, error) {
	var data [sourcePacketSize]byte
	if !p.valid() {
		return data, ErrProtocol
	}
	copy(data[:4], "KSC1")
	data[4], data[5], data[6] = p.kind, p.op, p.status
	binary.BigEndian.PutUint64(data[8:16], p.sequence)
	copy(data[16:32], p.binding[:])
	binary.BigEndian.PutUint64(data[32:40], p.reply)
	for i, kind := range []control.InputActionKind{control.InputKeyDown, control.InputKeyUp, control.InputButtonDown, control.InputButtonUp, control.InputPointerMove, control.InputWheel} {
		if p.action.Kind == kind {
			data[7] = byte(i + 1)
		}
	}
	code := p.action.Code
	if p.kind == sourceReply {
		code = uint32(p.decision)
	}
	binary.BigEndian.PutUint32(data[40:44], code)
	binary.BigEndian.PutUint32(data[44:48], uint32(p.action.DeltaX))
	binary.BigEndian.PutUint32(data[48:52], uint32(p.action.DeltaY))
	binary.BigEndian.PutUint32(data[52:56], uint32(p.x))
	if p.vertical {
		binary.BigEndian.PutUint32(data[52:56], 1)
	}
	data[56] = p.pressedEvidence
	copy(data[57:60], p.timing[:])
	if p.kind == sourceBoundary || p.kind == sourceCommand && p.op == sourceDeactivate {
		binary.BigEndian.PutUint32(data[60:64], uint32(p.height))
	}
	if p.kind == sourceReply && p.op == sourceActivate {
		bits := packSourceCapture(p.capture)
		binary.BigEndian.PutUint32(data[52:56], uint32(bits>>32))
		binary.BigEndian.PutUint32(data[60:64], uint32(bits))
		exact := p.captureExact.Wire()
		binary.BigEndian.PutUint32(data[40:44], exact[handoff.CaptureExactQueueToHandle])
		binary.BigEndian.PutUint32(data[44:48], exact[handoff.CaptureExactForegroundRequest])
		binary.BigEndian.PutUint32(data[48:52], exact[handoff.CaptureExactForegroundVerify])
	}
	return data, nil
}

func readSourcePacket(r io.Reader) (sourcePacket, error) {
	var data [sourcePacketSize]byte
	if _, err := io.ReadFull(r, data[:]); err != nil {
		return sourcePacket{}, err
	}
	if string(data[:4]) != "KSC1" || data[7] > 6 {
		return sourcePacket{}, ErrProtocol
	}
	p := sourcePacket{kind: data[4], op: data[5], status: data[6], sequence: binary.BigEndian.Uint64(data[8:16]), reply: binary.BigEndian.Uint64(data[32:40]), x: int32(binary.BigEndian.Uint32(data[52:56]))}
	if p.kind == sourceCommand && p.op == sourceStart && p.x == 1 {
		p.vertical, p.x = true, 0
	}
	activationReply := p.kind == sourceReply && p.op == sourceActivate
	extendedAuthority := activationReply && data[56] == sourceActivationAuthorityFlag
	extended := activationReply && (data[56] == sourceActivationIPCFlag || extendedAuthority)
	if extended {
		data[56] = 0
	}
	if activationReply && data[7] != 0 {
		return sourcePacket{}, ErrProtocol
	}
	if activationReply {
		bits := uint64(binary.BigEndian.Uint32(data[52:56]))<<32 | uint64(binary.BigEndian.Uint32(data[60:64]))
		var ok bool
		p.capture, ok = unpackSourceCapture(bits)
		if !ok {
			return sourcePacket{}, ErrProtocol
		}
		exact := [handoff.CaptureExactStageCount]uint32{
			binary.BigEndian.Uint32(data[40:44]),
			binary.BigEndian.Uint32(data[44:48]),
			binary.BigEndian.Uint32(data[48:52]),
		}
		p.captureExact, ok = handoff.CaptureNativeExactFromWire(exact)
		if !ok {
			return sourcePacket{}, ErrProtocol
		}
		p.x = 0
	} else if p.kind == sourceBoundary || p.kind == sourceCommand && p.op == sourceDeactivate {
		p.height = control.EdgeHeight(binary.BigEndian.Uint32(data[60:64]))
	} else if !zeroBytes(data[60:]) {
		return sourcePacket{}, ErrProtocol
	}
	p.pressedEvidence = data[56]
	copy(p.timing[:], data[57:60])
	copy(p.binding[:], data[16:32])
	if !activationReply && data[7] != 0 {
		p.action.Kind = []control.InputActionKind{control.InputKeyDown, control.InputKeyUp, control.InputButtonDown, control.InputButtonUp, control.InputPointerMove, control.InputWheel}[data[7]-1]
	}
	if !activationReply {
		p.action.Code = binary.BigEndian.Uint32(data[40:44])
		if p.kind == sourceReply {
			p.decision = peer.BoundaryAdmissionDecision(p.action.Code)
			p.action.Code = 0
		}
		p.action.DeltaX, p.action.DeltaY = int32(binary.BigEndian.Uint32(data[44:48])), int32(binary.BigEndian.Uint32(data[48:52]))
	}
	if !p.valid() {
		return sourcePacket{}, ErrProtocol
	}
	if extended {
		var tail [sourceActivationIPCSize]byte
		if _, err := io.ReadFull(r, tail[:]); err != nil {
			return sourcePacket{}, err
		}
		var clocks sourceActivationClocks
		for i := range clocks {
			clocks[i] = binary.BigEndian.Uint64(tail[i*8:])
		}
		var authority handoff.CaptureAuthorityProfile
		if extendedAuthority {
			var detail [sourceActivationAuthoritySize]byte
			if _, err := io.ReadFull(r, detail[:]); err != nil {
				return sourcePacket{}, err
			}
			wait, native := binary.BigEndian.Uint32(detail[:4]), binary.BigEndian.Uint32(detail[4:])
			if wait != 0 && native != 0 {
				authority = handoff.CaptureAuthorityProfile{Measured: true, WaitMicros: wait - 1, NativeMicros: native - 1}
				if !authority.Valid() {
					authority = handoff.CaptureAuthorityProfile{}
				}
			}
		}
		if clocks.usable() {
			p.captureIPC = &sourceActivationTrace{clocks: clocks, readAuthority: authority}
		}
	}
	return p, nil
}
