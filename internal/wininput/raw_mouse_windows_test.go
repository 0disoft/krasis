//go:build windows

package wininput

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"unsafe"
)

func TestAlignedRawInputBufferIsEightByteAligned(t *testing.T) {
	buffer, err := newAlignedRawInputBuffer(4096)
	if err != nil {
		t.Fatal(err)
	}
	if pointer := uintptr(unsafe.Pointer(&buffer.data[0])); pointer%rawInputBlockAlignment != 0 {
		t.Fatalf("buffer pointer %#x is not %d-byte aligned", pointer, rawInputBlockAlignment)
	}
}

func TestRawInputWindowCleanupReportsInvalidHandle(t *testing.T) {
	// No window, hook, input registration or desktop mutation is created.
	err := sourceStage("raw-window-destroy", destroyRawInputMessageWindow(0))
	if err == nil || SourceFailureStage(err) != "raw-window-destroy" {
		t.Fatal("failed raw window cleanup was hidden", err)
	}
}

func TestDrainBufferedStopsOnCancellationWithBatchesStillAvailable(t *testing.T) {
	for _, test := range []struct {
		name        string
		stopOnRead  int
		stopOnVisit int
		wantReads   int
		wantOrder   []int32
	}{
		{name: "before_first_read"},
		{name: "while_reading_second_batch", stopOnRead: 2, wantReads: 2, wantOrder: []int32{1}},
		{name: "while_visiting_second_batch", stopOnVisit: 2, wantReads: 2, wantOrder: []int32{1, 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader, err := newRawMouseReader()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if test.wantReads == 0 {
				cancel()
			}
			packetSize := uint32(unsafe.Sizeof(rawInputHeader{}) + unsafe.Sizeof(rawMouse{}))
			reads := 0
			reader.bufferCall = func(data []byte) (uint32, error) {
				reads++
				if reads > test.wantReads {
					t.Fatal("started another native read after cancellation")
				}
				if reads == test.stopOnRead {
					cancel()
				}
				writeRawMouseBlock(data, 0, rawInputHeader{Type: rimTypeMouse, Size: packetSize}, rawMouse{LastX: int32(reads)})
				return 1, nil // The native queue stays nonempty.
			}
			var visited []int32
			err = reader.drainBuffered(ctx, func(_ rawInputHeader, mouse rawMouse) error {
				visited = append(visited, mouse.LastX)
				if len(visited) == test.stopOnVisit {
					cancel()
				}
				return nil
			})
			if !errors.Is(err, context.Canceled) || reads != test.wantReads || !slices.Equal(visited, test.wantOrder) {
				t.Fatalf("drain = %v, native reads = %d, visited = %v; want canceled, %d, %v", err, reads, visited, test.wantReads, test.wantOrder)
			}
		})
	}
}

func TestVisitRawInputBlocksTraversesAlignedMousePackets(t *testing.T) {
	headerSize := uintptr(unsafe.Sizeof(rawInputHeader{}))
	packetSize := headerSize + unsafe.Sizeof(rawMouse{})
	stride := alignRawInputBlock(packetSize)
	buffer := make([]byte, stride*2)
	writeRawMouseBlock(buffer, 0, rawInputHeader{Type: rimTypeMouse, Size: uint32(packetSize), Device: 0}, rawMouse{LastX: -4})
	writeRawMouseBlock(buffer, stride, rawInputHeader{Type: rimTypeMouse, Size: uint32(packetSize), Device: 9}, rawMouse{LastY: 6})

	var got []rawMouse
	err := visitRawInputBlocks(buffer, 2, func(_ rawInputHeader, mouse rawMouse) error {
		got = append(got, mouse)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].LastX != -4 || got[1].LastY != 6 {
		t.Fatalf("visited packets = %+v", got)
	}
}

func TestVisitRawInputBlocksRejectsTruncatedAndZeroSizedPackets(t *testing.T) {
	headerSize := uintptr(unsafe.Sizeof(rawInputHeader{}))
	buffer := make([]byte, headerSize)
	*(*rawInputHeader)(unsafe.Pointer(&buffer[0])) = rawInputHeader{Type: rimTypeMouse, Size: 0}
	err := visitRawInputBlocks(buffer, 1, func(rawInputHeader, rawMouse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "invalid size") {
		t.Fatalf("zero-sized block error = %v", err)
	}

	packetSize := headerSize + unsafe.Sizeof(rawMouse{})
	buffer = make([]byte, packetSize-1)
	*(*rawInputHeader)(unsafe.Pointer(&buffer[0])) = rawInputHeader{Type: rimTypeMouse, Size: uint32(packetSize)}
	err = visitRawInputBlocks(buffer, 1, func(rawInputHeader, rawMouse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("truncated block error = %v", err)
	}
}

func writeRawMouseBlock(buffer []byte, offset uintptr, header rawInputHeader, mouse rawMouse) {
	pointer := unsafe.Pointer(&buffer[offset])
	*(*rawInputHeader)(pointer) = header
	*(*rawMouse)(unsafe.Add(pointer, unsafe.Sizeof(rawInputHeader{}))) = mouse
}
