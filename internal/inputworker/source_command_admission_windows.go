//go:build windows

package inputworker

import (
	"context"
	"time"
)

// A command proof is local, single-use and bound to this exact owner/op. It
// never survives writer contention and cannot be supplied by a wire peer.
type sourceCommandCheck struct {
	owner   *sourceClient
	op      byte
	elapsed time.Duration
	err     error
	used    bool
}

func (check *sourceCommandCheck) validate(c *sourceClient, ctx context.Context, op byte) error {
	if check.owner != c || check.op != op || check.used || ctx == nil {
		return ErrAuthority
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	check.used = true
	if check.err != nil {
		return check.err
	}
	if op == sourceBoundaryAck {
		// Its fresh presence check just returned before immediate TryLock.
		// A credit receipt grants no input: match heartbeat's immutable-handle
		// fence, without submitting a second native query under the wire gate.
		return sourcePinnedOwnerPresent(c.channel.authority)
	}
	// Full SCM/WTS authorization just finished without waiting for the gate.
	// Before bytes, still reject a closed or exited pinned service owner.
	return c.channel.authorizePresence(ctx)
}

func (c *sourceClient) call(ctx context.Context, op byte, reference ...uint64) (sourcePacket, error) {
	if ctx == nil {
		return sourcePacket{}, ErrAuthority
	}
	budget := time.Second
	if op == sourceActivate {
		budget = sourceActivationReplyTimeout
	} else if op == sourceStop {
		budget = RecoveryTimeout + time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if op == sourceActivate {
		ctx = context.WithValue(ctx, sourceCommandAuthorityKey{}, true)
		ctx = (&sourcePresenceTiming{}).context(ctx)
	}
	// Stop owns pending-reply draining and retirement, including an already
	// retired owner whose live authority is no longer queryable.
	if op == sourceStop {
		c.stopRequested.Store(true)
		c.commandWaiting.Add(1)
		defer c.commandWaiting.Add(-1)
		started := time.Now()
		if err := c.mu.LockContext(ctx); err != nil {
			return sourcePacket{}, err
		}
		defer c.mu.Unlock()
		c.lockWait = time.Since(started)
		return c.callLocked(ctx, op, reference...)
	}
	var waited, authorization time.Duration
	for {
		// Complete stream retirement owns the final native deactivation. A
		// concurrent local return must never close the pipe it is waiting on.
		if op == sourceDeactivate && c.stopRequested.Load() {
			return sourcePacket{}, nil
		}
		if ctx == nil {
			return sourcePacket{}, ErrAuthority
		}
		if err := ctx.Err(); err != nil {
			return sourcePacket{}, deferSourceReceipt(op, err)
		}
		started := time.Now()
		var err error
		if op == sourceBoundaryAck {
			err = c.channel.authorizeReceiptPresence(ctx) // Unsent receipts grant no input; retain native ownership without fencing.
		} else {
			err = c.channel.authorizeInput(ctx, false)
		}
		authorization += time.Since(started)
		if ctx.Err() != nil {
			if !c.commandPreflightExpired.Swap(true) && c.timing.emit != nil {
				emitTiming(c.timing.emit, "installed_source_command_preflight_expired")
			}
			if c.channel.authority.fenced.Load() {
				c.epoch.Store(0)
				return sourcePacket{}, ctx.Err()
			}
			return sourcePacket{}, deferSourceReceipt(op, ctx.Err()) // No wire request or epoch exists.
		}
		// Unsent native authorization is not wire demand: maintenance must
		// continue while this query is blocked. Publish priority only now.
		c.commandWaiting.Add(1)
		started = time.Now()
		if c.mu.TryLock() {
			defer c.mu.Unlock()
			defer c.commandWaiting.Add(-1)
			c.lockWait = waited + time.Since(started)
			proof := &sourceCommandCheck{owner: c, op: op, elapsed: authorization, err: err}
			return c.callLockedAuthorized(ctx, op, nil, proof, reference...)
		}
		// Discard the full proof when another request owns the wire. Wait for
		// that bounded request, then reauthorize outside the gate before retry.
		if err := c.mu.LockContext(ctx); err != nil {
			c.commandWaiting.Add(-1)
			return sourcePacket{}, deferSourceReceipt(op, err)
		}
		c.mu.Unlock()
		waited += time.Since(started)
		c.commandWaiting.Add(-1)
	}
}
