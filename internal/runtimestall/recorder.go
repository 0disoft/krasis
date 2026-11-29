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
const slowGrantDelay = 250 * time.Millisecond

type traceSource interface {
	Start() error
	Stop()
	WriteTo(io.Writer) (int64, error)
}

type snapshotKind uint8

const (
	latencySample snapshotKind = iota
	grantSample
	slowGrantSample
	terminalSnapshot
	wtsSample
	releasePreInstallSample
)

type Recorder struct {
	request          chan snapshotKind
	done             chan struct{}
	cancel           context.CancelFunc
	requested        atomic.Bool
	sampled          atomic.Bool
	grantSampled     atomic.Bool
	slowGrantSampled atomic.Bool
	readySampled     atomic.Uint32
}

// Start is opt-in for this process only; ordinary and service launches stay off.
func Start(ctx context.Context, base string, event func(string)) *Recorder {
	if os.Getenv(Environment) != "1" {
		return nil
	}
	source := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: 10 * time.Second, MaxBytes: 2 << 20})
	return start(ctx, source, func(s traceSource, kind snapshotKind) error {
		return saveSnapshot(base, s, kind.fileName())
	}, event, lifetime)
}

func start(parent context.Context, source traceSource, save func(traceSource, snapshotKind) error, event func(string), ttl time.Duration) *Recorder {
	if err := source.Start(); err != nil {
		event("runtime_trace_start_failed")
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	// Each of the six request kinds can be queued at most once.
	r := &Recorder{request: make(chan snapshotKind, 6), done: make(chan struct{}), cancel: cancel}
	event("runtime_trace_enabled")
	go func() {
		defer cancel()
		defer close(r.done)
		defer source.Stop()
		timer := time.NewTimer(ttl)
		defer timer.Stop()
		writeSnapshot := func(kind snapshotKind) {
			if err := save(source, kind); err != nil {
				event(saveFailureCode(err))
			} else if code := kind.readySavedCode(); code != "" {
				event(code)
			} else if kind == terminalSnapshot {
				event("runtime_trace_saved")
			} else if kind == slowGrantSample {
				event("runtime_trace_slow_grant_saved")
			} else if kind == grantSample {
				event("runtime_trace_grant_saved")
			} else {
				event("runtime_trace_sample_saved")
			}
		}
		flushReady := func() {
			for {
				select {
				case kind := <-r.request:
					if kind.readySavedCode() != "" {
						writeSnapshot(kind)
					}
				default:
					return
				}
			}
		}
		for {
			select {
			case <-ctx.Done():
				flushReady()
				// Normal teardown joins failure producers before Close. Preserve their
				// terminal request even when cancellation wins the select.
				if r.requested.Load() {
					writeSnapshot(terminalSnapshot)
				}
				return
			case <-timer.C:
				flushReady()
				if r.requested.Load() {
					writeSnapshot(terminalSnapshot)
				} else {
					event("runtime_trace_expired")
				}
				return
			case kind := <-r.request:
				if kind.readySavedCode() != "" {
					writeSnapshot(kind)
					continue
				}
				if kind != terminalSnapshot && r.requested.Load() {
					continue // A queued sample cannot precede a requested failure.
				}
				if (kind == latencySample && r.grantSampled.Load()) ||
					(kind == grantSample && r.slowGrantSampled.Load()) {
					continue // Keep the grant sample in the existing trace slot.
				}
				writeSnapshot(kind)
				if kind == terminalSnapshot {
					flushReady()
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

// RequestGrantSample keeps the first successful inbound grant and lets the
// first slow grant replace it. A final failure still takes precedence.
func (r *Recorder) RequestGrantSample(elapsed time.Duration) {
	if r == nil || r.requested.Load() {
		return
	}
	kind := grantSample
	if elapsed >= slowGrantDelay {
		if !r.slowGrantSampled.CompareAndSwap(false, true) {
			return
		}
		r.grantSampled.Store(true)
		kind = slowGrantSample
	} else if !r.grantSampled.CompareAndSwap(false, true) {
		return
	}
	select {
	case r.request <- kind:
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
