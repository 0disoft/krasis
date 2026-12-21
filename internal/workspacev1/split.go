package workspacev1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/0disoft/krasis/internal/control"
)

// Screen describes the visible desktop after compositor rotation and scaling.
// Physical is a local opaque identifier. Stamp changes on reconfiguration.
type Screen struct {
	Physical   string
	Stamp      uint64
	Rect       control.MonitorRect
	ScaleMilli uint32
	Rotation   uint16
}

func (s Screen) Valid() bool {
	return ValidHex(s.Physical, 32) && s.Stamp != 0 && s.Rect.Valid() && s.Rect.Width <= 65536 && s.Rect.Height <= 65536 && s.ScaleMilli > 0 && s.Rotation < 360 && s.Rotation%90 == 0
}

func (s Screen) extent(edge control.ScreenEdge) int32 {
	if edge.Vertical() {
		return s.Rect.Width
	}
	return s.Rect.Height
}

// ConfirmScreen rejects ambiguous identities, internal seams, and stale
// approvals even when the replacement monitor has identical dimensions.
func ConfirmScreen(saved Screen, current []Screen, edge control.ScreenEdge) error {
	if !saved.Valid() || len(current) == 0 || len(current) > 16 {
		return ErrDenied
	}
	rects := make([]control.MonitorRect, len(current))
	match := -1
	for i, s := range current {
		if !s.Valid() {
			return ErrDenied
		}
		rects[i] = s.Rect
		if s.Physical == saved.Physical {
			if match >= 0 || s != saved {
				return ErrStale
			}
			match = i
		}
	}
	idx, ok := control.ExteriorMonitor(rects, edge)
	if !ok || idx != match {
		return ErrDenied
	}
	return nil
}

// A segment references a separately reviewed pair, never a transitive grant.
type Segment struct {
	Target, PairDigest string
	Route              Route
	Screen             Screen
}

// SplitSegment seeds a draft with the existing outbound route. Editing
// the returned segment leaves the approved single-target layout intact.
func (d Document) SplitSegment(target Screen) (Segment, error) {
	digest, err := d.PairDigest()
	if err != nil {
		return Segment{}, err
	}
	peer := d.Other()
	route, ok := d.Spaces[d.Active].Routes[SeedID("route", d.Active+d.Local)]
	if !ok || !target.Valid() || !d.Permissions(d.Local, peer).Input ||
		d.Displays[route.From.Display].Device != d.Local || d.Displays[route.To.Display].Device != peer {
		return Segment{}, ErrDenied
	}
	return Segment{Target: peer, PairDigest: digest, Route: route, Screen: target}, nil
}

type Split struct {
	Revision uint64
	Source   string
	Screen   Screen
	Segments []Segment
}

type Crossing struct {
	Target, Display string
	Edge            control.ScreenEdge
	Height          control.EdgeHeight
	X, Y            int32
}

// Edit returns a separate draft. The caller confirms its digest before use.
func (s Split) Edit(expected uint64, segments []Segment) (Split, error) {
	if s.Revision != expected || expected == ^uint64(0) {
		return Split{}, ErrStale
	}
	s.Revision++
	s.Segments = slices.Clone(segments)
	slices.SortFunc(s.Segments, func(a, b Segment) int { return int(a.Route.From.Span.Start) - int(b.Route.From.Span.Start) })
	if err := s.Validate(); err != nil {
		return Split{}, err
	}
	return s, nil
}

func (s Split) Validate() error {
	if s.Revision == 0 || !ValidHex(s.Source, 32) || !s.Screen.Valid() || len(s.Segments) < 2 || len(s.Segments) > 16 {
		return ErrInvalid
	}
	from := s.Segments[0].Route.From
	if !from.Edge.Valid() || !ValidHex(from.Display, 32) {
		return ErrInvalid
	}
	ids := map[string]bool{s.Source: true, from.Display: true}
	lastPercent, lastPixel := int32(-1), int32(-1)
	for _, part := range s.Segments {
		r := part.Route
		if !ValidHex(part.Target, 32) || !ValidHex(part.PairDigest, 64) || !ValidHex(r.To.Display, 32) || !part.Screen.Valid() ||
			r.From.Display != from.Display || r.From.Edge != from.Edge || r.To.Edge != from.Edge.Opposite() ||
			(r.Rearm != 32 && r.Rearm != 64 && r.Rearm != 128) {
			return ErrInvalid
		}
		for _, id := range []string{part.Target, r.To.Display, part.PairDigest} {
			if ids[id] {
				return ErrInvalid
			}
			ids[id] = true
		}
		lo, hi, ok := r.From.Span.PixelBounds(s.Screen.extent(from.Edge))
		if !ok || lo <= lastPixel || r.From.Span.Start <= lastPercent {
			return ErrInvalid
		}
		if _, _, ok = r.To.Span.PixelBounds(part.Screen.extent(r.To.Edge)); !ok {
			return ErrInvalid
		}
		lastPixel, lastPercent = hi, r.From.Span.End
	}
	return nil
}

func (s Split) Digest() (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), nil
}

// Resolve checks the actual exterior pixel in desktop units before
// normalization. Never clamp an off-screen event into an adjacent segment.
func (s Split) Resolve(x, y int32) (Crossing, error) {
	if err := s.Validate(); err != nil {
		return Crossing{}, err
	}
	rect := s.Screen.Rect
	edge := s.Segments[0].Route.From.Edge
	if !rect.Contains(x, y) {
		return Crossing{}, ErrDenied
	}
	axis, along, width, extent := x-rect.Left, y-rect.Top, rect.Width, rect.Height
	if edge.Vertical() {
		axis, along, width, extent = along, axis, extent, width
	}
	if edge.Low() && axis != 0 || !edge.Low() && axis != width-1 {
		return Crossing{}, ErrDenied
	}

	for _, part := range s.Segments {
		r := part.Route
		lo, hi, ok := r.From.Span.PixelBounds(extent)
		if !ok || along < lo || along > hi {
			continue
		}
		// Use the rounded physical endpoints on both sides. Mapping
		// the original percentage can shift the first pixel by one.
		to := part.Screen.Rect
		targetExtent := part.Screen.extent(r.To.Edge)
		start, end, ok := r.To.Span.PixelBounds(targetExtent)
		if !ok {
			return Crossing{}, ErrDenied
		}
		width := int64(hi - lo)
		pos := start + int32((int64(along-lo)*int64(end-start)+width/2)/width)
		mapped, ok := r.To.Span.Capture(control.NormalizeEdgeHeight(pos, 0, targetExtent), targetExtent)
		if !ok {
			return Crossing{}, ErrDenied
		}
		entry := Crossing{Target: part.Target, Display: r.To.Display, Edge: r.To.Edge, Height: mapped, X: to.Left, Y: to.Top}
		if edge.Vertical() {
			entry.X += pos
			if edge.Low() {
				entry.Y += to.Height - 1
			}
		} else {
			entry.Y += pos
			if edge.Low() {
				entry.X += to.Width - 1
			}
		}
		return entry, nil
	}
	return Crossing{}, ErrDenied
}
