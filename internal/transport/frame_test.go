package transport

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestFrameWriterUsesOneWritePerFrameAndPreservesWireBytes(t *testing.T) {
	var wire bytes.Buffer
	calls := 0
	writer, err := NewWriter(frameWriteFunc(func(data []byte) (int, error) {
		calls++
		return wire.Write(data)
	}))
	if err != nil {
		t.Fatal(err)
	}
	frames := []Frame{
		{Kind: MessageInput, Payload: bytes.Repeat([]byte{0xff}, 2048)},
		{Kind: MessageControl, Payload: []byte("grant")},
		{Kind: MessageHeartbeat},
		{Kind: MessageDisconnect},
		{Kind: MessageInput, Payload: bytes.Repeat([]byte{0x42}, int(MaxPayloadSize))},
	}
	for _, frame := range frames {
		wire.Reset()
		calls = 0
		if err := writer.WriteFrame(frame); err != nil {
			t.Fatal(err)
		}
		want := append(headerWith('K', ProtocolVersion, byte(frame.Kind), 0, uint32(len(frame.Payload))), frame.Payload...)
		if calls != 1 || !bytes.Equal(wire.Bytes(), want) {
			t.Fatalf("frame kind %d: writes = %d, wire matches = %t", frame.Kind, calls, bytes.Equal(wire.Bytes(), want))
		}
	}
}

func TestFrameWriterCompletesPartialWritesWithoutDuplicatingBytes(t *testing.T) {
	var wire bytes.Buffer
	writer, _ := NewWriter(frameWriteFunc(func(data []byte) (int, error) {
		return wire.Write(data[:min(3, len(data))])
	}))
	want := Frame{Kind: MessageInput, Payload: []byte("partial")}
	if err := writer.WriteFrame(want); err != nil {
		t.Fatal(err)
	}
	reader, _ := NewReader(&wire)
	got, err := reader.ReadFrame()
	if err != nil || got.Kind != want.Kind || !bytes.Equal(got.Payload, want.Payload) || wire.Len() != 0 {
		t.Fatalf("partial writes changed frame: %+v, %v, remaining = %d", got, err, wire.Len())
	}
}

func TestFrameWriterStopsOnFailedOrZeroProgressWrite(t *testing.T) {
	cause := errors.New("transport write failed")
	for _, test := range []struct {
		name string
		n    int
		err  error
		want error
	}{
		{name: "partial failure", n: 3, err: cause, want: cause},
		{name: "zero progress", want: io.ErrShortWrite},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			writer, _ := NewWriter(frameWriteFunc(func([]byte) (int, error) {
				calls++
				return test.n, test.err
			}))
			err := writer.WriteFrame(Frame{Kind: MessageInput, Payload: []byte("input")})
			if !errors.Is(err, test.want) || calls != 1 {
				t.Fatalf("error = %v, calls = %d", err, calls)
			}
		})
	}
}

type frameWriteFunc func([]byte) (int, error)

func (write frameWriteFunc) Write(data []byte) (int, error) { return write(data) }

func TestFrameRoundTrip(t *testing.T) {
	frames := []Frame{
		{Kind: MessageControl, Payload: []byte("lease")},
		{Kind: MessageInput, Payload: []byte{0, 1, 2, 3}},
		{Kind: MessageHeartbeat},
	}
	var wire bytes.Buffer
	writer, err := NewWriter(&wire)
	if err != nil {
		t.Fatalf("NewWriter() error = %v", err)
	}
	for _, frame := range frames {
		if err := writer.WriteFrame(frame); err != nil {
			t.Fatalf("WriteFrame() error = %v", err)
		}
	}
	reader, err := NewReader(&wire)
	if err != nil {
		t.Fatalf("NewReader() error = %v", err)
	}
	for index, want := range frames {
		got, err := reader.ReadFrame()
		if err != nil {
			t.Fatalf("ReadFrame(%d) error = %v", index, err)
		}
		if got.Kind != want.Kind || !bytes.Equal(got.Payload, want.Payload) {
			t.Fatalf("ReadFrame(%d) = %#v, want %#v", index, got, want)
		}
	}
}

func TestFrameReaderHandlesFragmentedInput(t *testing.T) {
	var wire bytes.Buffer
	writer, _ := NewWriter(&wire)
	want := Frame{Kind: MessageInput, Payload: []byte("fragmented")}
	if err := writer.WriteFrame(want); err != nil {
		t.Fatalf("WriteFrame() error = %v", err)
	}
	reader, _ := NewReader(oneByteReader{source: bytes.NewReader(wire.Bytes())})
	got, err := reader.ReadFrame()
	if err != nil {
		t.Fatalf("ReadFrame() error = %v", err)
	}
	if got.Kind != want.Kind || !bytes.Equal(got.Payload, want.Payload) {
		t.Fatalf("ReadFrame() = %#v, want %#v", got, want)
	}
}

func TestFrameReaderReportsOnlyByteCountsDuringFragmentedFrame(t *testing.T) {
	var wire bytes.Buffer
	writer, _ := NewWriter(&wire)
	want := Frame{Kind: MessageInput, Payload: []byte("fragmented")}
	if err := writer.WriteFrame(want); err != nil {
		t.Fatal(err)
	}
	reader, _ := NewReader(oneByteReader{source: bytes.NewReader(wire.Bytes())})
	var calls, bytesRead int
	reader.SetReadProgressObserver(func(count int, at time.Time) {
		if count != 1 || at.IsZero() {
			t.Errorf("progress count=%d at=%v", count, at)
		}
		calls++
		bytesRead += count
	})
	got, err := reader.ReadFrame()
	if err != nil || got.Kind != want.Kind || !bytes.Equal(got.Payload, want.Payload) {
		t.Fatalf("frame=%+v err=%v", got, err)
	}
	if calls != len(wire.Bytes()) || bytesRead != len(wire.Bytes()) {
		t.Fatalf("read progress calls=%d bytes=%d wire=%d", calls, bytesRead, wire.Len())
	}
}

func TestFrameRejectsInvalidHeaderBeforePayloadAllocation(t *testing.T) {
	tests := []struct {
		name string
		wire []byte
		want error
	}{
		{name: "magic", wire: headerWith('X', ProtocolVersion, byte(MessageInput), 0, 0), want: ErrInvalidFrame},
		{name: "version", wire: headerWith('K', ProtocolVersion+1, byte(MessageInput), 0, 0), want: ErrUnsupportedFrame},
		{name: "kind", wire: headerWith('K', ProtocolVersion, 99, 0, 0), want: ErrUnsupportedFrame},
		{name: "flags", wire: headerWith('K', ProtocolVersion, byte(MessageInput), 1, 0), want: ErrUnsupportedFrame},
		{name: "oversized", wire: headerWith('K', ProtocolVersion, byte(MessageInput), 0, MaxPayloadSize+1), want: ErrPayloadTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reader, _ := NewReader(bytes.NewReader(test.wire))
			_, err := reader.ReadFrame()
			if !errors.Is(err, test.want) {
				t.Fatalf("ReadFrame() error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestFrameRejectsTruncatedPayload(t *testing.T) {
	wire := append(headerWith('K', ProtocolVersion, byte(MessageInput), 0, 3), 1, 2)
	reader, _ := NewReader(bytes.NewReader(wire))
	_, err := reader.ReadFrame()
	if !errors.Is(err, ErrInvalidFrame) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("ReadFrame() error = %v", err)
	}
}

func TestFrameReaderDistinguishesCleanCloseFromTruncatedHeader(t *testing.T) {
	reader, _ := NewReader(bytes.NewReader(nil))
	_, err := reader.ReadFrame()
	if !errors.Is(err, io.EOF) || errors.Is(err, ErrInvalidFrame) {
		t.Fatalf("clean close error = %v, want only io.EOF", err)
	}

	reader, _ = NewReader(bytes.NewReader(frameMagic[:2]))
	_, err = reader.ReadFrame()
	if !errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, ErrInvalidFrame) {
		t.Fatalf("truncated header error = %v", err)
	}
}

func TestFrameWriterRejectsInvalidOrOversizedFrame(t *testing.T) {
	writer, _ := NewWriter(io.Discard)
	if err := writer.WriteFrame(Frame{Kind: 99}); !errors.Is(err, ErrUnsupportedFrame) {
		t.Fatalf("invalid kind error = %v", err)
	}
	if err := writer.WriteFrame(Frame{Kind: MessageInput, Payload: make([]byte, MaxPayloadSize+1)}); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("oversized payload error = %v", err)
	}
}

func TestFrameNetPipePreservesOrder(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	writer, _ := NewWriter(left)
	reader, _ := NewReader(right)
	want := []Frame{
		{Kind: MessageControl, Payload: []byte("grant")},
		{Kind: MessageInput, Payload: []byte("down")},
		{Kind: MessageHeartbeat},
	}
	writeDone := make(chan error, 1)
	go func() {
		for _, frame := range want {
			if err := writer.WriteFrame(frame); err != nil {
				writeDone <- err
				return
			}
		}
		writeDone <- nil
	}()
	for index, expected := range want {
		got, err := reader.ReadFrame()
		if err != nil {
			t.Fatalf("ReadFrame(%d) error = %v", index, err)
		}
		if got.Kind != expected.Kind || !bytes.Equal(got.Payload, expected.Payload) {
			t.Fatalf("ReadFrame(%d) = %#v, want %#v", index, got, expected)
		}
	}
	if err := <-writeDone; err != nil {
		t.Fatalf("writer error = %v", err)
	}
}

func headerWith(magicFirst byte, version, kind byte, flags uint16, payloadSize uint32) []byte {
	header := make([]byte, headerSize)
	copy(header[0:4], frameMagic[:])
	header[0] = magicFirst
	header[4] = version
	header[5] = kind
	binary.BigEndian.PutUint16(header[6:8], flags)
	binary.BigEndian.PutUint32(header[8:12], payloadSize)
	return header
}

type oneByteReader struct {
	source io.Reader
}

func (reader oneByteReader) Read(target []byte) (int, error) {
	if len(target) > 1 {
		target = target[:1]
	}
	return reader.source.Read(target)
}

func BenchmarkWorkspaceFrame(b *testing.B) {
	var wire bytes.Buffer
	w, err := NewWriter(&wire)
	if err != nil {
		b.Fatal(err)
	}
	if err := w.WriteFrame(Frame{Kind: MessageControl, Payload: make([]byte, MaxPayloadSize)}); err != nil {
		b.Fatal(err)
	}
	var src bytes.Reader
	r, err := NewReader(&src)
	if err != nil {
		b.Fatal(err)
	}
	buf := make([]byte, MaxPayloadSize)
	b.SetBytes(int64(MaxPayloadSize))
	b.ReportAllocs()
	for b.Loop() {
		src.Reset(wire.Bytes())
		f, err := r.ReadFrameInto(buf)
		if err != nil || len(f.Payload) != int(MaxPayloadSize) {
			b.Fatal(err)
		}
	}
}

func TestFrameIntoReusesOnlySufficientStorage(t *testing.T) {
	var wire bytes.Buffer
	w, err := NewWriter(&wire)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"longer", "end"} {
		if err := w.WriteFrame(Frame{Kind: MessageControl, Payload: []byte(data)}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := NewReader(&wire)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	first, err := r.ReadFrameInto(buf)
	if err != nil {
		t.Fatal(err)
	}
	last, err := r.ReadFrameInto(buf)
	if err != nil || string(first.Payload) != "longer" || string(last.Payload) != "end" || &last.Payload[0] != &buf[0] {
		t.Fatal(first, last, err)
	}
}

func BenchmarkInputFrameRead(b *testing.B) {
	var wire bytes.Buffer
	writer, err := NewWriter(&wire)
	if err != nil {
		b.Fatal(err)
	}
	if err := writer.WriteFrame(Frame{Kind: MessageInput, Payload: make([]byte, 96)}); err != nil {
		b.Fatal(err)
	}
	var src bytes.Reader
	reader, err := NewReader(&src)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		src.Reset(wire.Bytes())
		frame, err := reader.ReadFrame()
		if err != nil || frame.Kind != MessageInput || len(frame.Payload) != 96 {
			b.Fatal(frame.Kind, len(frame.Payload), err)
		}
	}
}
