package peerupdate

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

func imageAdmissionDIB(width, height int) []byte {
	data := make([]byte, 40+width*height*4)
	binary.LittleEndian.PutUint32(data, 40)
	binary.LittleEndian.PutUint32(data[4:], uint32(width))
	binary.LittleEndian.PutUint32(data[8:], uint32(height))
	binary.LittleEndian.PutUint16(data[12:], 1)
	binary.LittleEndian.PutUint16(data[14:], 32)
	data[40] = 37
	return data
}

func TestQueueOwnedClipboardImagePreservesImmutableSnapshot(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	for format, data := range map[string][]byte{"png": encoded.Bytes(), "dib": imageAdmissionDIB(8, 3)} {
		t.Run(format, func(t *testing.T) {
			m := testManager(t)
			m.generation = 591
			peer := strings.Repeat("a", 64)
			if err := m.SetClipboardPeer(peer); err != nil {
				t.Fatal(err)
			}
			owned := bytes.Clone(data)
			start := &owned[0]
			if err := m.QueueOwnedClipboardImage(context.Background(), peer, format, owned); err != nil {
				t.Fatal(err)
			}
			owned = nil // The operation now has sole custody.
			if m.clipboard.out == nil || &m.clipboard.out.Data[0] != start {
				t.Fatal("the decoded image was copied before admission")
			}
			snapshot := m.clipboardOutgoing(peer, m.clipboard.out.ID)
			if snapshot == nil || snapshot.Format != format || snapshot.size != len(data) {
				t.Fatal("transfer metadata changed")
			}
			borrowed := bytes.Clone(data)
			if _, err := m.SyncClipboardPayload(peer, &ClipboardValue{Format: format, Data: borrowed}, ""); err != nil {
				t.Fatal(err)
			}
			borrowed[len(borrowed)-1] ^= 0xff
			if !bytes.Equal(m.clipboard.out.Data, data) {
				t.Fatal("public caller can mutate the new clipboard payload")
			}
			if got, err := io.ReadAll(snapshot.body); err != nil || !bytes.Equal(got, data) {
				t.Fatal("replacement changed bytes already in flight", err)
			}
		})
	}
}

func TestQueueOwnedClipboardImageKeepsValidationAndConsent(t *testing.T) {
	m := testManager(t)
	peer := strings.Repeat("a", 64)
	data := imageAdmissionDIB(4, 4)
	if err := m.QueueOwnedClipboardImage(context.Background(), peer, "dib", bytes.Clone(data)); err != ErrDenied {
		t.Fatal("unselected peer admitted an image", err)
	}
	m.generation = 68
	if err := m.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	m.generation = 591
	if err := m.QueueOwnedClipboardImage(context.Background(), peer, "dib", bytes.Clone(data)); err != ErrDenied {
		t.Fatal("older text-only consent admitted an image", err)
	}
	if err := m.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	for format, invalid := range map[string][]byte{"files": data, "dib": data[:len(data)-1], "png": data} {
		if err := m.QueueOwnedClipboardImage(context.Background(), peer, format, bytes.Clone(invalid)); err != ErrDenied {
			t.Fatal("invalid owned payload admitted", format, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.QueueOwnedClipboardImage(ctx, peer, "dib", bytes.Clone(data)); err != context.Canceled || m.clipboard.out != nil {
		t.Fatal("cancelled image was admitted", err)
	}
}

// Include the one allocation made by the local binary decoder. This is a
// synthetic sender-admission benchmark, not a network or native paste timer.
func BenchmarkClipboardImageAdmission(b *testing.B) {
	for _, size := range []struct {
		name          string
		width, height int
	}{{"8MiB", 2048, 1024}, {"32MiB", 4096, 2048}} {
		source := imageAdmissionDIB(size.width, size.height)
		for _, path := range []struct {
			name  string
			clone bool
		}{{"borrowed", true}, {"owned", false}} {
			b.Run(size.name+"/"+path.name, func(b *testing.B) {
				var elapsed []time.Duration
				b.SetBytes(int64(len(source)))
				b.ReportAllocs()
				for b.Loop() {
					start := time.Now()
					data := make([]byte, len(source))
					if _, err := io.ReadFull(bytes.NewReader(source), data); err != nil {
						b.Fatal(err)
					}
					value, err := prepareClipboardValue(&ClipboardValue{Format: "dib", Data: data}, path.clone)
					if err != nil || len(value.Data) != len(source) {
						b.Fatal("valid synthetic image rejected", err)
					}
					elapsed = append(elapsed, time.Since(start))
				}
				slices.Sort(elapsed)
				b.ReportMetric(float64(elapsed[(len(elapsed)*95-1)/100].Microseconds())/1000, "p95-ms/op")
			})
		}
	}
}
