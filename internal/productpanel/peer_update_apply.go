package productpanel

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

var ErrPeerUpdateLaunch = errors.New("peer update launch failed")

type peerUpdateApplyClient interface {
	Update(context.Context, localapi.UpdateRequest) (localapi.UpdateResult, error)
}

// ApplyPeerUpdate is the legacy controller's handoff. A lost APPLY response
// gets a cleanup budget independent of the request, while a failed launch
// reports on the current request context.
func ApplyPeerUpdate(ctx, lifetime context.Context, c peerUpdateApplyClient, peer, id string, launch func(localapi.UpdateResult) error) (localapi.UpdateResult, error) {
	return applyPeerUpdate(ctx, lifetime, ctx, c, peer, id, launch)
}

func applyPeerUpdate(ctx, lifetime, launchCleanup context.Context, c peerUpdateApplyClient, peer, id string, launch func(localapi.UpdateResult) error) (localapi.UpdateResult, error) {
	r, err := c.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "APPLY", Peer: peer, ID: id})
	if err != nil {
		reportPeerUpdateApplyFailure(lifetime, nil, c, peer, id)
		return localapi.UpdateResult{}, err
	}
	if r.Code == "apply_ready" {
		if err := launch(r); err != nil {
			reportPeerUpdateApplyFailure(lifetime, launchCleanup, c, peer, id)
			return r, errors.Join(ErrPeerUpdateLaunch, err)
		}
	}
	return r, nil
}

func reportPeerUpdateApplyFailure(lifetime, cleanup context.Context, c peerUpdateApplyClient, peer, id string) {
	if cleanup == nil {
		var cancel context.CancelFunc
		cleanup, cancel = context.WithTimeout(lifetime, 5*time.Second)
		defer cancel()
	}
	_, _ = c.Update(cleanup, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "APPLY_FAILED", Peer: peer, ID: id})
}
