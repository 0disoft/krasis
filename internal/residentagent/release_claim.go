package residentagent

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

type releaseClaimLifetime struct {
	timer      *time.Timer
	peerExpiry func() bool
}

// A claim shares the Connect/Pair/peer-update mutex. It never disconnects input.
// The request ID binds rollback to this owner; a crashed UI cannot fence forever.
func (o *Operations) ReleaseClaim(ctx context.Context, id string, generation int, revision string, claim bool) (localapi.OperationResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if ctx.Err() != nil || o.root.Err() != nil {
		return rejected("operation_cancelled"), nil
	}
	if !claim {
		if o.releaseClaimID != id || o.updateTargetGeneration != generation || o.updateTargetRevision != revision {
			return rejected("claim_changed"), nil
		}
		o.clearReleaseClaimLocked()
		return completed("release_released"), nil
	}
	if o.updateApplying || o.sessionDone != nil || o.inputSwitch != nil || o.sessionFaulted {
		return rejected("agent_busy"), nil
	}
	if p, ok := o.pairing.(interface{ Active() bool }); ok && p.Active() {
		return rejected("agent_busy"), nil
	}
	if o.updates != nil && !o.updates.HoldFilesForMaintenance() {
		return rejected("file_transfer_busy"), nil
	}
	o.beginReleaseClaimLocked(generation, revision, id, 3*time.Minute, nil)
	return completed("release_claimed"), nil
}

func (o *Operations) beginReleaseClaimLocked(generation int, revision, requestID string, timeout time.Duration, peerExpiry func() bool) *releaseClaimLifetime {
	claim := &releaseClaimLifetime{peerExpiry: peerExpiry}
	o.updateApplying, o.updateTargetGeneration, o.updateTargetRevision, o.releaseClaimID = true, generation, revision, requestID
	o.releaseClaim = claim
	claim.timer = time.AfterFunc(timeout, func() { o.expireReleaseClaim(claim) })
	return claim
}

func (o *Operations) expireReleaseClaim(claim *releaseClaimLifetime) {
	o.mu.Lock()
	defer o.mu.Unlock()
	// Stop cannot retract a callback already waiting for mu. An independent
	// lifetime also fences release/reacquire with the same external request ID.
	if o.releaseClaim == claim {
		if claim.peerExpiry != nil && !claim.peerExpiry() {
			return
		}
		o.clearReleaseClaimLocked()
		if claim.peerExpiry != nil {
			o.recordLocked("peer_update_apply_timeout")
		}
	}
}

func (o *Operations) clearReleaseClaimLocked() {
	if o.releaseClaim != nil {
		o.releaseClaim.timer.Stop()
		o.releaseClaim = nil
	}
	if o.updateApplying && o.updates != nil {
		o.updates.ReleaseFilesForMaintenance()
	}
	o.updateApplying = false
	o.updateTargetGeneration = 0
	o.updateTargetRevision = ""
	o.releaseClaimID = ""
}
