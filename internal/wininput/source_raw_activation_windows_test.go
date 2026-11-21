//go:build windows

package wininput

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/0disoft/krasis/internal/control"
)

func TestRawMoveCannotReplayAfterGrant(t *testing.T) {
	sink := &recordingSourceSink{sent: make(chan control.InputAction, 4)}
	session := startSourceSession(t, 4, sink)
	session.Deactivate()
	pointer := newSourcePointerState(point{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	owner := &sourceRawActivation{ctx: ctx}
	session.rawActivation = owner.activate
	reader, err := newRawMouseReader()
	if err != nil {
		t.Fatal(err)
	}

	packetSize := uint32(unsafe.Sizeof(rawInputHeader{}) + unsafe.Sizeof(rawMouse{}))
	header := rawInputHeader{Type: rimTypeMouse, Size: packetSize}
	// These packets have already arrived but their WM_INPUTs are still
	// pending on the native queue when the activation message is processed.
	backlog := []int32{37, 42}
	reader.bufferCall = func(data []byte) (uint32, error) {
		if len(backlog) == 0 {
			return 0, nil
		}
		writeRawMouseBlock(data, 0, header, rawMouse{LastX: backlog[0]})
		backlog = backlog[1:]
		return 1, nil
	}
	reader.dataCall = func(_ uintptr, data []byte, size *uint32) (uint32, error) {
		*size = packetSize
		if data == nil {
			return 0, nil
		}
		writeRawMouseBlock(data, 0, header, rawMouse{LastX: -9, LastY: 5})
		return packetSize, nil
	}
	ready, done := make(chan uintptr, 1), make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		var bootstrap message
		procPeekMessageW.Call(uintptr(unsafe.Pointer(&bootstrap)), 0, 0, 0, pmNoRemove)
		threadID, _, _ := procGetCurrentThreadID.Call()
		owner.threadID.Store(threadID)
		defer owner.threadID.Store(0)
		if err := postSourceReady(threadID); err != nil {
			done <- err
			return
		}
		done <- runSourceRawMessageLoop(ctx, func() { ready <- threadID }, reader,
			func(header rawInputHeader, mouse rawMouse) error {
				return routeRawMouse(session, nil, pointer, header, mouse)
			}, owner)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("raw input loop = %v", err)
			}
		case <-time.After(time.Second):
			t.Error("raw input loop did not stop")
		}
	})
	var threadID uintptr
	select {
	case threadID = <-ready:
	case <-time.After(time.Second):
		t.Fatal("raw input owner did not start")
	}
	if err := session.Activate(); err != nil {
		t.Fatal(err)
	}
	// The first post-grant WM_INPUT reaches the normal read path.
	if posted, _, err := procPostThreadMessageW.Call(threadID, wmInput, 0, 1); posted == 0 {
		t.Fatal("posting test WM_INPUT:", err)
	}
	want := control.InputAction{Kind: control.InputPointerMove, DeltaX: -9, DeltaY: 5}
	if got := receiveAction(t, sink.sent); got != want {
		t.Fatalf("first remote action = %+v, want %+v", got, want)
	}
	select {
	case extra := <-sink.sent:
		t.Fatalf("unexpected remote action: %+v", extra)
	default:
	}
}
