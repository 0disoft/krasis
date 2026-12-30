package residentagent

import (
	"context"
	"errors"
	"os"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/buildinfo"
	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func (o *Operations) UIReady(ctx context.Context, pid uint32) (localapi.OperationResult, error) {
	if ctx.Err() != nil || !o.verifiedUI(pid) {
		return rejected("ui_unverified"), nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.uiReadyAt, o.uiReadyPID = time.Now(), pid
	return completed("ui_ready"), nil
}
func (o *Operations) uiReadySince(since time.Time) bool {
	o.mu.Lock()
	at, pid := o.uiReadyAt, o.uiReadyPID
	o.mu.Unlock()
	return at.After(since) && time.Since(at) < time.Minute && o.verifiedUI(pid)
}

func (o *Operations) verifiedUI(pid uint32) bool {
	if runtime.GOOS == "linux" {
		return packagedUIReady(pid)
	}
	return o.currentUIRecord() && launchrecord.UIProcessMatches(o.localAppData, pid)
}

func (o *Operations) currentUIRecord() bool {
	record, err := launchrecord.Load(o.localAppData)
	return err == nil && matchingUIRecord(record, localapi.AgentGeneration, buildinfo.Read().Revision)
}

func matchingUIRecord(record launchrecord.Record, generation int, revision string) bool {
	return len(revision) == 40 && record.Generation == generation && record.Revision == revision
}

func (o *Operations) OpenApp(ctx context.Context, r localapi.AppOpenRequest) (localapi.AppOpenResult, error) {
	result := localapi.AppOpenResult{Code: "rejected"}
	if o.updates == nil || !o.updateAuthorized(ctx, "", r.Peer) {
		return result, nil
	}
	if r.Action == "CONNECT_STATUS" {
		result.ID, result.Code = r.ID, o.updates.PeerConnectStatus(r.Peer, r.ID)
		return result, nil
	}
	if r.Action == "CONNECT" && r.ID == "" {
		id, err := o.updates.QueuePeerConnect(r.Peer)
		if errors.Is(err, peerupdate.ErrBusy) {
			result.Code = "busy"
		} else if err == nil {
			result.Code, result.ID = "queued", id
		}
		return result, nil
	}
	if r.Action == "STATUS" {
		result.ID, result.Code = r.ID, o.updates.AppOpenStatus(r.Peer, r.ID)
		return result, nil
	}
	if r.Action != "START" || r.ID != "" {
		return result, nil
	}
	id, err := o.updates.QueueAppOpen(r.Peer)
	if errors.Is(err, peerupdate.ErrBusy) {
		result.Code = "busy"
		return result, nil
	}
	if err == nil {
		result.Code, result.ID = "queued", id
	}
	return result, nil
}

func (o *Operations) openUIForPeer(peer string) string {
	p, ok := o.updatePeer(peer)
	if !ok || !p.AllowInboundControl || !o.updateAuthorized(o.root, p.Alias, peer) {
		return "rejected"
	}
	err := o.launchPeerUI(o.root, func(path string) error {
		if !o.peerConnectAllowed(o.root, peer) {
			return peerupdate.ErrDenied
		}
		return launchrecord.StartPeerUI(path)
	})
	if err == nil {
		return "launch_requested"
	}
	if errors.Is(err, launchrecord.ErrMissing) || errors.Is(err, os.ErrNotExist) {
		return "launch_record_missing"
	}
	if errors.Is(err, launchrecord.ErrInvalid) {
		return "launch_record_invalid"
	}
	return "launch_failed"
}

func (o *Operations) launchPeerUI(ctx context.Context, start func(string) error) error {
	if runtime.GOOS == "linux" {
		path, err := packagedUIPath()
		if err != nil {
			return err
		}
		return start(path)
	}
	if o.currentUIRecord() {
		_, err := launchrecord.Relaunch(o.localAppData, "", start)
		return err
	}
	if o.updates == nil {
		return launchrecord.ErrMissing
	}
	return o.updates.RelaunchCurrentUI(ctx, start)
}
