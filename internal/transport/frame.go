package transport

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	ProtocolVersion uint8  = 1
	MaxPayloadSize  uint32 = 64 * 1024
	headerSize             = 12
)

var (
	frameMagic          = [4]byte{'K', 'R', 'A', 'S'}
	ErrInvalidFrame     = errors.New("invalid peer frame")
	ErrUnsupportedFrame = errors.New("unsupported peer frame")
	ErrPayloadTooLarge  = errors.New("peer frame payload too large")
)

type MessageKind uint8

const (
	MessageControl    MessageKind = 1
	MessageInput      MessageKind = 2
	MessageHeartbeat  MessageKind = 3
	MessageDisconnect MessageKind = 4
)

type Frame struct {
	Kind    MessageKind
	Payload []byte
}

type Reader struct {
	header     [headerSize]byte
	version    uint8
	source     io.Reader
	maxPayload uint32
	progress   func(int, time.Time)
	detail     func(int, time.Time)
}

func NewReader(source io.Reader) (*Reader, error) {
	if source == nil {
		return nil, errors.New("frame source is required")
	}
	return &Reader{version: ProtocolVersion, source: source, maxPayload: MaxPayloadSize}, nil
}

// SetReadProgressObserver must be called before ReadFrame starts. It reports
// only the count of TLS-decoded bytes read, never their contents.
func (reader *Reader) SetReadProgressObserver(observer func(int, time.Time)) {
	if reader != nil {
		reader.progress = observer
	}
}

// SetReadDetailObserver adds a session-scoped diagnostic callback without
// replacing the runtime progress observer. Configure before ReadFrame starts.
func (reader *Reader) SetReadDetailObserver(observer func(int, time.Time)) bool {
	if reader == nil {
		return false
	}
	reader.detail = observer
	return true
}

func (reader *Reader) Read(data []byte) (int, error) {
	n, err := reader.source.Read(data)
	if n > 0 && (reader.progress != nil || reader.detail != nil) {
		at := time.Now()
		if reader.progress != nil {
			reader.progress(n, at)
		}
		if reader.detail != nil {
			reader.detail(n, at)
		}
	}
	return n, err
}

func (reader *Reader) ReadFrame() (Frame, error) {
	return reader.ReadFrameInto(nil)
}

// ReadFrameInto borrows buf for the payload if it fits. Consume the returned
// frame before reusing buf. Larger frames get their own allocation.
func (reader *Reader) ReadFrameInto(buf []byte) (Frame, error) {
	header := &reader.header
	if _, err := io.ReadFull(reader, header[:]); errors.Is(err, io.EOF) {
		return Frame{}, io.EOF
	} else if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			err = errors.Join(ErrFrameHeaderTruncated, err)
		}
		return Frame{}, fmt.Errorf("%w: read header: %w", ErrInvalidFrame, err)
	}
	if [4]byte(header[0:4]) != frameMagic {
		return Frame{}, errors.Join(ErrInvalidFrame, ErrFrameMagic)
	}
	if header[4] != reader.version {
		return Frame{}, errors.Join(ErrUnsupportedFrame, ErrFrameVersion)
	}
	kind := MessageKind(header[5])
	if !kind.Valid() {
		return Frame{}, errors.Join(ErrUnsupportedFrame, ErrFrameKind)
	}
	if binary.BigEndian.Uint16(header[6:8]) != 0 {
		return Frame{}, errors.Join(ErrUnsupportedFrame, ErrFrameFlags)
	}
	payloadSize := binary.BigEndian.Uint32(header[8:12])
	if payloadSize > reader.maxPayload {
		return Frame{}, fmt.Errorf("%w: declared=%d maximum=%d", ErrPayloadTooLarge, payloadSize, reader.maxPayload)
	}
	var payload []byte
	if buf != nil && int(payloadSize) <= cap(buf) {
		payload = buf[:payloadSize:payloadSize]
	} else {
		payload = make([]byte, payloadSize)
	}
	if _, err := io.ReadFull(reader, payload); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			err = errors.Join(ErrFramePayloadTruncated, err)
		}
		return Frame{}, fmt.Errorf("%w: read payload: %w", ErrInvalidFrame, err)
	}
	return Frame{Kind: kind, Payload: payload}, nil
}

// Writer requires serialized calls, as provided by PeerConnection's write gate.
type Writer struct {
	version     uint8
	destination io.Writer
	maxPayload  uint32
	buffer      []byte
}

func NewWriter(destination io.Writer) (*Writer, error) {
	if destination == nil {
		return nil, errors.New("frame destination is required")
	}
	return &Writer{version: ProtocolVersion, destination: destination, maxPayload: MaxPayloadSize}, nil
}

func (writer *Writer) WriteFrame(frame Frame) error {
	return writer.writeFrame(frame, nil)
}

// Admission runs after encoding, immediately before the first stream write.
// Its rejection is the only proof that no TLS call has been made for this frame.
func (writer *Writer) writeFrame(frame Frame, admit func() error) error {
	if !frame.Kind.Valid() {
		return fmt.Errorf("%w: message kind %d", ErrUnsupportedFrame, frame.Kind)
	}
	if uint64(len(frame.Payload)) > uint64(writer.maxPayload) {
		return fmt.Errorf("%w: actual=%d maximum=%d", ErrPayloadTooLarge, len(frame.Payload), writer.maxPayload)
	}
	size := headerSize + len(frame.Payload)
	if cap(writer.buffer) < size {
		writer.buffer = make([]byte, size)
	}
	packet := writer.buffer[:size]
	header := packet[:headerSize]
	clear(header)
	copy(header[0:4], frameMagic[:])
	header[4] = writer.version
	header[5] = byte(frame.Kind)
	binary.BigEndian.PutUint32(header[8:12], uint32(len(frame.Payload)))
	copy(packet[headerSize:], frame.Payload)
	if admit != nil {
		if err := admit(); err != nil {
			return err
		}
	}
	if err := writeFull(writer.destination, packet); err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	return nil
}

func (kind MessageKind) Valid() bool {
	switch kind {
	case MessageControl, MessageInput, MessageHeartbeat, MessageDisconnect:
		return true
	default:
		return false
	}
}

func writeFull(destination io.Writer, data []byte) error {
	for len(data) > 0 {
		written, err := destination.Write(data)
		if err != nil {
			return err
		}
		if written <= 0 || written > len(data) {
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	return nil
}
