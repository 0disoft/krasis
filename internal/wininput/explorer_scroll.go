package wininput

// Only used for remote input while a Windows destination lease is armed.
// Preserve sub-notch motion between packets, including direction changes.
type explorerScroll struct {
	indicatorDone chan struct{}
	window        uintptr
	middleHeld    bool
	remainder     int32
}

func (s *explorerScroll) middle(window uintptr, down bool) bool {
	if !down {
		consumed := s.middleHeld
		s.middleHeld = false
		return consumed
	}
	if s.middleHeld {
		return true
	}
	if s.window == 0 && window == 0 {
		return false
	}
	s.middleHeld = true
	s.remainder = 0
	if s.window != 0 {
		s.cancel()
	} else {
		s.window = window
	}
	return true
}

func (s *explorerScroll) motion(window uintptr, dy int32) (int32, bool) {
	if window == 0 || s.window != window {
		s.cancel()
		return 0, false
	}
	const pixelsPerNotch = 24
	total := int64(s.remainder) + int64(dy)
	s.remainder = int32(total % pixelsPerNotch)
	return int32(-min(max(total/pixelsPerNotch, -100), 100) * 120), true
}

func (s *explorerScroll) cancel() {
	if s.indicatorDone != nil {
		close(s.indicatorDone)
		s.indicatorDone = nil
	}
	s.window = 0
	s.remainder = 0
}
