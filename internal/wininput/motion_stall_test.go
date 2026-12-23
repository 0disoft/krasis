package wininput

import (
	"errors"
	"math"
	"testing"
	"testing/synctest"
	"time"
)

func TestMotionStallChangesOnlySubsequentMoves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s motionStall
		var submissions, directWrites int
		slow := func() error { submissions++; time.Sleep(228 * time.Millisecond); return nil }
		direct := func() (bool, error) { directWrites++; return true, nil }
		start := time.Now()
		for range 100 {
			if err := s.move(slow, direct); err != nil {
				t.Fatal(err)
			}
		}
		if submissions != 1 || directWrites != 99 || time.Since(start) != 228*time.Millisecond {
			t.Fatal("repeated stall or lost move", submissions, directWrites)
		}
		failure := errors.New("unknown cursor outcome")
		if err := s.move(slow, func() (bool, error) { return true, failure }); err != failure || submissions != 1 {
			t.Fatal("retried uncertain write", err)
		}
		if err := s.move(slow, func() (bool, error) { return false, nil }); err != nil || submissions != 2 {
			t.Fatal("missing pre-write fallback", err)
		}
		time.Sleep(10 * time.Second)
		if err := s.move(slow, direct); err != nil || submissions != 3 {
			t.Fatal("relative motion not restored", err)
		}
	})
}

func TestMotionStallRequiresSuccessfulSlowMove(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s motionStall
		failure := errors.New("failed")
		direct := func() (bool, error) { t.Fatal("unexpected direct move"); return false, nil }
		for _, d := range []time.Duration{49 * time.Millisecond, 51 * time.Millisecond, 0} {
			var want error
			if d > 50*time.Millisecond {
				want = failure
			}
			if err := s.move(func() error { time.Sleep(d); return want }, direct); err != want {
				t.Fatal(err)
			}
		}
	})
}

func TestMotionCoordinate(t *testing.T) {
	for _, tc := range [][5]int32{
		{-100, 30, -1920, 1920, -70}, {0, -2000, -1920, 1920, -1920}, {1919, 10, -1920, 1920, 1919},
		{math.MaxInt32 - 1, 32767, 0, math.MaxInt32, math.MaxInt32 - 1},
		{math.MinInt32, -32767, math.MinInt32, 0, math.MinInt32},
	} {
		if got := motionCoordinate(tc[0], tc[1], tc[2], tc[3]); got != tc[4] {
			t.Fatal(tc, got)
		}
	}
}

func TestEntryMotionAvoidsFirstSubmissionAndEndsAfterPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s motionStall
		var relative, direct int
		move := func(eligible bool) {
			t.Helper()
			err := s.move(func() error { relative++; return nil }, func() (bool, error) {
				if !eligible {
					return false, nil
				}
				direct++
				return true, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		s.entered()
		time.Sleep(450 * time.Millisecond)
		for range 5 {
			move(true)
			time.Sleep(100 * time.Millisecond)
		}
		if direct != 5 || relative != 0 {
			t.Fatal("entry burst changed speed", direct, relative)
		}
		time.Sleep(50 * time.Millisecond)
		move(true)
		s.entered()
		move(false)
		time.Sleep(500 * time.Millisecond)
		move(true)
		if relative != 3 || direct != 5 {
			t.Fatal("fallback or expiry lost", relative, direct)
		}
		s.entered()
		move(true)
		if direct != 6 {
			t.Fatal("repeat crossing not armed")
		}
	})
}
