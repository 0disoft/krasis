package wininput

import (
	"errors"
	"fmt"

	"github.com/0disoft/krasis/internal/control"
)

const (
	MouseButtonLeft   uint32 = 1
	MouseButtonRight  uint32 = 2
	MouseButtonMiddle uint32 = 3
	MouseButtonX1     uint32 = 4
	MouseButtonX2     uint32 = 5

	extendedScanCodeFlag uint32 = 1 << 16
	scanCodeMask         uint32 = 0xFFFF
	cursorEntryInset            = 1
)

var (
	ErrUnsupportedInput = errors.New("unsupported Windows input")
	ErrInputInjection   = errors.New("Windows input injection failed")
	ErrCursorEntryState = errors.New("Windows cursor entry state is uncertain")
)

func EncodeScanCode(scanCode uint16, extended bool) (uint32, error) {
	if scanCode == 0 {
		return 0, fmt.Errorf("%w: scan code must not be zero", ErrUnsupportedInput)
	}
	code := uint32(scanCode)
	if extended {
		code |= extendedScanCodeFlag
	}
	return code, nil
}

func cursorEntryPoint(
	sourceEdge control.ScreenEdge,
	left int32,
	top int32,
	width int32,
	height int32,
	entryHeight ...control.EdgeHeight,
) (int32, int32, error) {
	if !sourceEdge.Valid() {
		return 0, 0, fmt.Errorf("%w: invalid source edge", ErrUnsupportedInput)
	}
	start, along := sourceEdge.Axis(left, top)
	size, span := sourceEdge.Axis(width, height)
	if size <= cursorEntryInset*2 || span <= 0 {
		return 0, 0, fmt.Errorf("%w: virtual screen dimensions are invalid", ErrUnsupportedInput)
	}
	end := int64(start) + int64(size) - 1
	if end > int64(^uint32(0)>>1) {
		return 0, 0, fmt.Errorf("%w: virtual screen coordinates overflow int32", ErrUnsupportedInput)
	}
	normal := start + cursorEntryInset
	if sourceEdge.Low() {
		normal = int32(end) - cursorEntryInset
	}
	var anchor control.EdgeHeight
	if len(entryHeight) != 0 {
		anchor = entryHeight[0]
	}
	tangent, err := anchor.Coordinate(along, span)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrUnsupportedInput, err)
	}
	x, y := sourceEdge.Point(normal, tangent)
	return x, y, nil
}

func decodeScanCode(code uint32) (uint16, bool, error) {
	if code&^(scanCodeMask|extendedScanCodeFlag) != 0 || code&scanCodeMask == 0 {
		return 0, false, fmt.Errorf("%w: invalid encoded scan code", ErrUnsupportedInput)
	}
	return uint16(code & scanCodeMask), code&extendedScanCodeFlag != 0, nil
}

func validateMouseButton(code uint32) error {
	switch code {
	case MouseButtonLeft, MouseButtonRight, MouseButtonMiddle, MouseButtonX1, MouseButtonX2:
		return nil
	default:
		return fmt.Errorf("%w: mouse button code is not supported", ErrUnsupportedInput)
	}
}
