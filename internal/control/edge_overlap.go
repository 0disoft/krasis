package control

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// EdgeSpan measures from the top of a left/right edge or the left of a
// top/bottom edge. Leave the outer two percent to the desktop.
type EdgeSpan struct {
	Start int32 `json:"start"`
	End   int32 `json:"end"`
}

func (s EdgeSpan) Valid() bool {
	return s.Start >= 2 && s.Start <= 93 && s.End >= 7 && s.End <= 98 && s.End-s.Start >= 5
}

func percentHeight(p int32) EdgeHeight {
	return EdgeHeight((int64(p)*edgeHeightScale+50)/100 + 1)
}

func (s EdgeSpan) Contains(h EdgeHeight) bool {
	return s.Valid() && h >= percentHeight(s.Start) && h <= percentHeight(s.End)
}

// Capture converts the inclusive physical endpoints (rounded to a pixel) back
// to wire coordinates. Clamp the subpixel rounding error before transmission.
func (s EdgeSpan) Capture(h EdgeHeight, extent int32) (EdgeHeight, bool) {
	lo, hi, ok := s.PixelBounds(extent)
	if !ok || h == 0 || !h.Valid() || h < NormalizeEdgeHeight(lo, 0, extent) || h > NormalizeEdgeHeight(hi, 0, extent) {
		return 0, false
	}
	return max(percentHeight(s.Start), min(percentHeight(s.End), h)), true
}

func (s EdgeSpan) PixelBounds(extent int32) (lo, hi int32, ok bool) {
	if !s.Valid() || extent <= 1 {
		return 0, 0, false
	}
	lo, _ = percentHeight(s.Start).Coordinate(0, extent)
	hi, _ = percentHeight(s.End).Coordinate(0, extent)
	return lo, hi, lo < hi
}

// EdgeOverlap is viewed from this device. A zero value is the legacy full
// edge. A partial edge always includes both ranges and requires peer agreement.
type EdgeOverlap struct {
	Local  EdgeSpan `json:"local"`
	Remote EdgeSpan `json:"remote"`
}

func (o EdgeOverlap) Enabled() bool { return o != (EdgeOverlap{}) }
func (o EdgeOverlap) Valid() bool   { return !o.Enabled() || o.Local.Valid() && o.Remote.Valid() }
func (o EdgeOverlap) Reversed() EdgeOverlap {
	return EdgeOverlap{Local: o.Remote, Remote: o.Local}
}

// FromRemote preserves progress within the shared segment. The resulting
// height is still relative to the entire local display for existing adapters.
func (o EdgeOverlap) FromRemote(h EdgeHeight) (EdgeHeight, bool) {
	if !o.Enabled() {
		return h, h.Valid()
	}
	if !o.Valid() || !o.Remote.Contains(h) {
		return 0, false
	}
	from, fromEnd := percentHeight(o.Remote.Start), percentHeight(o.Remote.End)
	to, toEnd := percentHeight(o.Local.Start), percentHeight(o.Local.End)
	div := int64(fromEnd - from)
	return to + EdgeHeight((int64(h-from)*int64(toEnd-to)+div/2)/div), true
}

// Profile is this end's edge and its two bands. It names only strict,
// printable values and contains no device identity, display mode or address.
func (o EdgeOverlap) Profile(edge ScreenEdge) string {
	if !edge.Valid() || !o.Enabled() || !o.Valid() {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d:%d:%d", edge, o.Local.Start, o.Local.End, o.Remote.Start, o.Remote.End)
}

func ParseEdgeProfile(raw string) (ScreenEdge, EdgeOverlap, error) {
	var o EdgeOverlap
	p := strings.Split(raw, ":")
	if len(p) != 5 || len(raw) > 18 {
		return "", o, ErrInvalidBoundaryConfig
	}
	edge := ScreenEdge(p[0])
	for i, dst := range []*int32{&o.Local.Start, &o.Local.End, &o.Remote.Start, &o.Remote.End} {
		n, err := strconv.ParseInt(p[i+1], 10, 32)
		if err != nil {
			return "", EdgeOverlap{}, err
		}
		*dst = int32(n)
	}
	if want := o.Profile(edge); want == "" || want != raw {
		return "", EdgeOverlap{}, errors.New("invalid partial edge profile")
	}
	return edge, o, nil
}
