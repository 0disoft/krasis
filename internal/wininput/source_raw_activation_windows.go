//go:build windows

package wininput

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

const (
	wmSourceRawActivate       = 0x8028
	sourceRawActivationBudget = 100 * time.Millisecond
)

type sourceRawActivation struct {
	ctx      context.Context
	threadID atomic.Uintptr
	pending  atomic.Pointer[sourceRawActivationRequest]
}

type sourceRawActivationRequest struct {
	ctx     context.Context
	commit  func(context.Context) error
	result  chan error
	claimed atomic.Bool // Commit and caller cancellation compete for this request.
}

func (owner *sourceRawActivation) activate(commit func(context.Context) error) error {
	threadID := owner.threadID.Load()
	if threadID == 0 {
		return errors.New("source raw input owner is unavailable")
	}
	ctx, cancel := context.WithTimeout(owner.ctx, sourceRawActivationBudget)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	request := &sourceRawActivationRequest{ctx: ctx, commit: commit, result: make(chan error, 1)}
	if !owner.pending.CompareAndSwap(nil, request) {
		return errors.New("source raw input activation is already pending")
	}
	defer owner.pending.CompareAndSwap(request, nil)
	posted, _, postErr := procPostThreadMessageW.Call(threadID, wmSourceRawActivate, 0, 0)
	if posted == 0 && request.claimed.CompareAndSwap(false, true) {
		return fmt.Errorf("PostThreadMessageW(source raw activation) failed: %w", postErr)
	}
	select {
	case err := <-request.result:
		return err
	case <-ctx.Done():
		if request.claimed.CompareAndSwap(false, true) {
			return ctx.Err()
		}
		// The owner already claimed the commit. Return its actual result.
		return <-request.result
	}
}

func (owner *sourceRawActivation) handle(reader *rawMouseReader, visit func(rawInputHeader, rawMouse) error) error {
	request := owner.pending.Load()
	if request == nil || request.claimed.Load() {
		return nil
	}
	// Both the current WM_INPUT and buffered reads run on this thread. Reach
	// an empty native queue before publishing the generation, then let the
	// ordinary message loop read the first input queued beyond that boundary.
	err := reader.drainBuffered(request.ctx, visit)
	if request.claimed.CompareAndSwap(false, true) {
		if err == nil {
			request.result <- request.commit(request.ctx)
		} else {
			request.result <- err
		}
	}
	if err == context.Canceled || err == context.DeadlineExceeded {
		return nil // Decline this grant; the raw input owner can keep running.
	}
	return sourceWorkerStage("raw-buffer", err)
}
