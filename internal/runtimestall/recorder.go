// Package runtimestall captures bounded local latency and failure traces.
// It never annotates traces with input, clipboard, peer or credential values.
package runtimestall

import (
	"context"
	"io"
	"os"
	"runtime/trace"
	"sync/atomic"
	"time"
)

const Environment = "KRASIS_RUNTIME_TRACE"
const lifetime = 15 * time.Minute

type traceSource interface {
	Start() error
	Stop()
	WriteTo(io.Writer) (int64, error)
}

type snapshotKind uint8

const (
	latencySample snapshotKind = iota
	grantSample
	terminalSnapshot
)

type Recorder struct {
	request      chan snapshotKind
	done         chan struct{}
	cancel       context.CancelFunc
	requested    atomic.Bool
	sampled      atomic.Bool
	grantSampled atomic.Bool
}

// Start is opt-in for this process only; ordinary and service launches stay off.
func Start(ctx context.Context, base string, event func(string)) *Recorder {
	if os.Getenv(Environment) != "1" {
		return nil
	}
	source := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: 10 * time.Second, MaxBytes: 2 << 20})
	return start(ctx, source, func(s traceSource) error { return save(base, s) }, event, lifetime)
}

func start(parent context.Context, source traceSource, save func(traceSource) error, event func(string), ttl time.Duration) *Recorder {
	if err := source.Start(); err != nil {
		event("runtime_trace_start_failed")
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	r := &Recorder{request: make(chan snapshotKind, 3), done: make(chan struct{}), cancel: cancel}
	event("runtime_trace_enabled")
	go func() {
		defer cancel()
		defer close(r.done)
		defer source.Stop()
		timer := time.NewTimer(ttl)
		defer timer.Stop()
		writeSnapshot := func(kind snapshotKind) {
			if err := save(source); err != nil {
				event(saveFailureCode(err))
			} else if kind == terminalSnapshot {
				event("runtime_trace_saved")
			} else if kind == grantSample {
				event("runtime_trace_grant_saved")
			} else {
				event("runtime_trace_sample_saved")
			}
		}
		for {
			select {
			case <-ctx.Done():
				// Normal teardown joins failure producers before Close. Preserve their
				// terminal request even when cancellation wins the select.
				if r.requested.Load() {
					writeSnapshot(terminalSnapshot)
				}
				return
			case <-timer.C:
				if r.requested.Load() {
					writeSnapshot(terminalSnapshot)
				} else {
					event("runtime_trace_expired")
				}
				return
			case kind := <-r.request:
				if kind != terminalSnapshot && r.requested.Load() {
					continue // A queued sample cannot precede a requested failure.
				}
				if kind == latencySample && r.grantSampled.Load() {
					continue // Keep the grant sample in the existing trace slot.
				}
				writeSnapshot(kind)
				if kind == terminalSnapshot {
					return
				}
			}
		}
	}()
	return r
}

// Request captures the final failure and cannot wait for flushing or disk I/O.
func (r *Recorder) Request() {
	if r == nil || !r.requested.CompareAndSwap(false, true) {
		return
	}
	select {
	case r.request <- terminalSnapshot:
	default:
	}
}

// RequestSample retains one latency sample without consuming the final failure
// snapshot. Both requests are nonblocking and use the same bounded recorder and
// existing output slots; the final failure replaces the earlier sample.
func (r *Recorder) RequestSample() {
	if r == nil || r.requested.Load() || r.grantSampled.Load() || !r.sampled.CompareAndSwap(false, true) {
		return
	}
	select {
	case r.request <- latencySample:
	default:
	}
}

// RequestGrantSample captures the first successful inbound grant even if an
// earlier latency sample used its slot. Only a terminal failure can replace it.
func (r *Recorder) RequestGrantSample() {
	if r == nil || r.requested.Load() || !r.grantSampled.CompareAndSwap(false, true) {
		return
	}
	select {
	case r.request <- grantSample:
	default:
	}
}

func (r *Recorder) Close() {
	if r == nil {
		return
	}
	r.cancel()
	select {
	case <-r.done:
	case <-time.After(2 * time.Second):
	}
}
