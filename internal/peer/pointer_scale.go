package peer

import "github.com/0disoft/krasis/internal/control"

type pointerRemainder struct {
	session, epoch string
	x, y           int64
}

func (p *pointerRemainder) scale(a control.InputAction, stream control.OutboundStream, percent int) control.InputAction {
	if percent < 50 || percent > 200 {
		*p = pointerRemainder{}
		return a
	}
	if stream.SessionID != p.session || stream.Epoch != p.epoch {
		*p = pointerRemainder{session: stream.SessionID, epoch: stream.Epoch}
	}
	if a.Kind != control.InputPointerMove {
		return a
	}
	axis := func(delta int32, remainder *int64) int32 {
		amount := int64(delta)*int64(percent) + *remainder
		*remainder = amount % 100
		// The source queue bounds each axis before scaling. At 200% the
		// result can occupy two frames. Keep it intact until the write.
		const limit = 2 * control.MaxInputDelta
		return int32(max(-limit, min(limit, amount/100)))
	}
	a.DeltaX = axis(a.DeltaX, &p.x)
	a.DeltaY = axis(a.DeltaY, &p.y)
	return a
}
