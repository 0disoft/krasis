package control

// PointerPath represents the result of a contiguous run of moves for any
// starting pixel on one monitor. Clamping after every move is significant:
// a push against an edge followed by a reversal cannot be replaced by a sum.
type PointerPath struct {
	first InputEnvelope
	count int
	rect  MonitorRect
	x, y  axisPath
}
type axisPath struct{ shift, low, high int64 }

const MaxPathMoves = 4096

func (a *axisPath) step(d, left, size int32) {
	lo, hi := int64(left), int64(left)+int64(size)-1
	a.shift += int64(d)
	a.low = max(lo, min(hi, a.low+int64(d)))
	a.high = max(lo, min(hi, a.high+int64(d)))
}
func (a axisPath) at(x int32) int32 { return int32(max(a.low, min(a.high, int64(x)+a.shift))) }
func (p *PointerPath) Append(rect MonitorRect, e InputEnvelope, a InputAction) bool {
	if !rect.Valid() || e.SessionID == "" || e.Epoch == "" || e.Sequence == 0 || a.Kind != InputPointerMove || a.Validate() != nil || p.count >= MaxPathMoves {
		return false
	}
	if p.count == 0 {
		p.first, p.rect = e, rect
		p.x = axisPath{low: int64(rect.Left), high: int64(rect.Left) + int64(rect.Width) - 1}
		p.y = axisPath{low: int64(rect.Top), high: int64(rect.Top) + int64(rect.Height) - 1}
	} else if rect != p.rect || e != p.Envelope(p.count) || e.Sequence <= p.first.Sequence {
		return false
	}
	p.x.step(a.DeltaX, rect.Left, rect.Width)
	p.y.step(a.DeltaY, rect.Top, rect.Height)
	p.count++
	return true
}
func (p *PointerPath) Count() int                   { return p.count }
func (p *PointerPath) Envelope(i int) InputEnvelope { e := p.first; e.Sequence += uint64(i); return e }
func (p *PointerPath) Target(rect MonitorRect, x, y int32) (int32, int32, bool) {
	if p.count == 0 || p.rect != rect || !rect.Contains(x, y) {
		return 0, 0, false
	}
	return p.x.at(x), p.y.at(y), true
}

// Concat composes two clamped translations without dropping reversals at
// an edge. Each axis maps x to clamp(x+shift, low, high).
func (p *PointerPath) Concat(next PointerPath) bool {
	if p.count == 0 || next.count == 0 || p.count+next.count > MaxPathMoves || p.rect != next.rect || next.first != p.Envelope(p.count) || next.first.Sequence <= p.first.Sequence {
		return false
	}
	join := func(a, b axisPath) axisPath {
		return axisPath{shift: a.shift + b.shift, low: int64(b.at(int32(a.low))), high: int64(b.at(int32(a.high)))}
	}
	p.x, p.y = join(p.x, next.x), join(p.y, next.y)
	p.count += next.count
	return true
}
