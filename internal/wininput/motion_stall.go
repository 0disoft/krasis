package wininput

import "time"

// Owned by one serialized native command loop. A slow successful submission
// can change only FUTURE moves. Never retry a write, even on unknown outcome.
type motionStall struct {
	until      time.Time
	entryUntil time.Time
}

const motionStallThreshold = 50 * time.Millisecond

// Cover the first movement after the grant without waiting for a slow
// relative call. Keep the same speed through a continuous crossing gesture.
func (s *motionStall) entered() {
	s.entryUntil = time.Now().Add(500 * time.Millisecond)
}

func (s *motionStall) move(relative func() error, direct func() (bool, error)) error {
	now := time.Now()
	entry := now.Before(s.entryUntil)
	if entry || now.Before(s.until) {
		used, err := direct()
		if entry && used && err == nil {
			s.entryUntil = time.Now().Add(150 * time.Millisecond)
		}
		if used || err != nil {
			return err
		}
	}
	start := time.Now()
	err := relative()
	if err == nil && time.Since(start) >= motionStallThreshold {
		s.until = time.Now().Add(10 * time.Second)
	}
	return err
}

// Screen origins may be negative. Clamp after widening, with exclusive
// upper bounds, even for a coalesced delta that crosses the whole screen.
func motionCoordinate(position, delta, low, high int32) int32 {
	return int32(max(int64(low), min(int64(high)-1, int64(position)+int64(delta))))
}
