//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"runtime"
	"time"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func (o *Operations) configureWorkspaceData() { o.updates.WorkspaceDataScope = o.desktopDataScope }

func (o *Operations) desktopCutoverBlock(r v1.PairReview) string {
	if o.updates == nil {
		return ""
	}
	if r.Send.Files != r.Receive.Files {
		return "file_grant_mismatch"
	}
	if !o.updates.WorkspaceDataIdle() {
		return "files_pending"
	}
	peer, _, _, _, scope := o.updates.DesktopClipboardPolicy(time.Now())
	if peer != "" && (peer != r.Peer || !r.Send.Text || !r.Receive.Text ||
		(scope == "" || scope == "images") && (!r.Send.Images || !r.Receive.Images) ||
		scope == "" && !r.Send.Files) {
		return "clipboard_mismatch"
	}
	return ""
}

// Each isolated build has a single audience. Promotion requires a reviewed
// source change. Neither CLI flags nor peer observations can raise the ceiling.
var workspaceAudience = "TEST"

const reviewedWorkspaceStage = "TEST"

func workspaceRing() string {
	return admittedRing(workspaceAudience, reviewedWorkspaceStage)
}

func admittedRing(audience, ceiling string) string {
	switch ceiling {
	case "VERIFIED":
		if audience == "VERIFIED" {
			return audience
		}
		fallthrough
	case "OPT_IN":
		if audience == "OPT_IN" {
			return audience
		}
		fallthrough
	case "TEST":
		if audience == "TEST" {
			return audience
		}
	}
	return "OFF"
}

type workspaceCombination struct{ Local, Remote string }

// Populate only after both upgrade orders, withdrawal and OS release drills.
var verifiedCombinations = map[workspaceCombination]bool{}

func (o *Operations) rolloutAllows(peer string) bool {
	ring := workspaceRing()
	if ring == "TEST" && o.updates == nil {
		// Isolated test agents can run without a management listener.
		// Both ends must still exchange activate-v1 before journal prepare.
		return true
	}
	if ring == "OFF" || o.updates == nil || o.updates.WorkspaceRuntime == nil {
		return false
	}
	remote, platform := o.updates.InspectWorkspaceRuntime(peer, time.Now())
	if remote.Ring != ring || remote.Mode == "LEGACY" {
		return false
	}
	return ring == "TEST" || ring == "OPT_IN" || verifiedCombinations[workspaceCombination{runtime.GOOS, platform}]
}
