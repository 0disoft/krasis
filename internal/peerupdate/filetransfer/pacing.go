package filetransfer

import "time"

// ChunkProgress follows verified offsets in one direction only.
type ChunkProgress struct {
	id     string
	offset int64
	at     time.Time
}

func (s *ChunkProgress) Observe(id string, offset int64, now time.Time) (slow, congested bool) {
	if s.id == id {
		dt := now.Sub(s.at)
		if offset == s.offset && dt >= 0 {
			return dt >= time.Second, false
		}
		slow = dt < 0 || offset < s.offset
		congested = !slow && dt >= 250*time.Millisecond && float64(offset-s.offset)/dt.Seconds() < 256*1024
	}
	*s = ChunkProgress{id, offset, now}
	return
}

// Require a quiet interval before counting fresh healthy replies again.
type Recovery struct{ until time.Time }

func (r *Recovery) Observe(now time.Time, backoff bool) {
	if backoff {
		r.until = now.Add(3 * time.Second)
	}
}
func (r Recovery) Ready(now time.Time) bool { return !now.Before(r.until) }
