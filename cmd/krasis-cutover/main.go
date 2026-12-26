//go:build workspace_preview && (linux || windows)

// Command krasis-cutover is an isolated, interactive rehearsal client.
// It has no implicit control directory and never starts the desktop agent.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stderr))
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) int {
	check := len(args) == 5 && args[2] == "--check" && args[3] == "connect" && args[4] != ""
	if len(args) != 2 && !check || !filepath.IsAbs(args[0]) {
		fmt.Fprintln(out, "Usage: krasis-cutover ABSOLUTE_CONTROL_DIR REVIEW.json [--check connect ALIAS]")
		return 2
	}
	file, err := os.Open(args[1])
	if err != nil {
		fmt.Fprintln(out, "Cannot open review file.")
		return 2
	}
	defer file.Close()
	var q localapi.CutoverRequest
	limit := &io.LimitedReader{R: file, N: 8193}
	decoder := json.NewDecoder(limit)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&q) != nil || decoder.Decode(new(any)) != io.EOF || limit.N == 0 || !q.Valid() || q.Approval != "" {
		fmt.Fprintln(out, "Invalid review. Supply the local staged settings without approval.")
		return 2
	}
	client, err := localapi.OpenClient(args[0])
	if err != nil {
		fmt.Fprintln(out, "Preview agent unavailable.")
		return 1
	}
	if check {
		if q.Intent != "group-status" {
			return 2
		}
		trust, e := client.Trust(ctx)
		if e != nil || !uniqueTarget(trust, args[4], q.Review.Peer) {
			fmt.Fprintln(out, "No unique approved peer.")
			return 1
		}
		r, e := client.Cutover(ctx, q)
		g := r.Group
		if e != nil || r.Code != "group_status" || !canReviewOriginal(g) {
			fmt.Fprintln(out, "No idle upgraded group.")
			return 1
		}
		var id [16]byte
		rand.Read(id[:])
		q.Intent = "session"
		if g.Schema == appsettings.InputTransitionSchema {
			q.Intent = "session-v4"
		}
		q.Group = &v2.Command{Group: g.ID, Expected: g.Floor, Revision: g.Revision, ID: fmt.Sprintf("%x", id)}
		r, e = client.Cutover(ctx, q)
		if e != nil || r.Code != "review" || r.Group == nil || r.Group.ID != g.ID {
			fmt.Fprintln(out, "Original pair not approved. Check the current assignment, grants and generation.")
			return 1
		}
		if json.NewEncoder(out).Encode(q) != nil {
			return 1
		}
		return 0
	}
	return confirm(ctx, client.Cutover, q, in, out)
}

func canReviewOriginal(g *localapi.GroupStatus) bool {
	if g != nil && g.Schema == appsettings.InputTransitionSchema {
		return !g.Outstanding && (g.Phase == "upgrade-v4_done" || g.Phase == "released")
	}
	if g == nil || g.Schema != v2.Schema || g.Outstanding {
		return false
	}
	switch g.Phase {
	case "released", "upgrade_done":
		return true
	case "swap_aborted", "swap_committed":
		return g.AssignedID == g.ID && g.MultipleGroups
	}
	return false
}

func confirm(ctx context.Context, call func(context.Context, localapi.CutoverRequest) (localapi.CutoverResult, error), q localapi.CutoverRequest, in io.Reader, out io.Writer) int {
	review, err := call(ctx, q)
	if err == nil {
		switch review.Code {
		case "group_status":
			if review.Group == nil {
				return 1
			}
			returnCode := json.NewEncoder(out).Encode(review.Group)
			if returnCode != nil {
				return 1
			}
			return 0
		case "unsupported":
			if q.ConfirmedSession() {
				fmt.Fprintln(out, "Cursor readback requires installed Windows input or Ubuntu X11. On Wayland, review session on both PCs for sequential input. No fallback attempted.")
			} else {
				fmt.Fprintln(out, "Unsupported capability. No fallback attempted.")
			}
			return 1
		case "motion_sealed":
			fmt.Fprintln(out, "Input is locked. This device no longer has the original motion release evidence. Keep the journal intact. Do not start another exchange.")
			return 1
		case "input_v4_required":
			fmt.Fprintln(out, "This pair requires session-v4. Review rollback-v4 on both PCs before using an older input mode.")
			return 1
		case "files_pending":
			fmt.Fprintln(out, "Finish or cancel pending file jobs before activation.")
			return 1
		case "file_grant_mismatch":
			fmt.Fprintln(out, "Desktop file sharing requires reciprocal file grants. Keep the current mode or review both grants.")
			return 1
		case "clipboard_mismatch":
			fmt.Fprintln(out, "Clipboard selection or scope exceeds this review. Keep the current mode or narrow the clipboard selection.")
			return 1
		}
	}
	if err != nil || review.Code != "review" || !v1.ValidHex(review.Approval, 64) {
		fmt.Fprintln(out, "Review unavailable. Check the preview agent, staging revision and pairing.")
		return 1
	}
	if q.Group != nil {
		if review.Group == nil || review.Group.ID != q.Group.Group {
			return 1
		}
		if q.Exchange() {
			if !review.Group.Swap {
				return 1
			}
			fmt.Fprintf(out, "Four-device %s / transaction %s / current phase %s\n", q.Intent, q.Group.ID, review.Group.Phase)
			if q.JointMotion {
				fmt.Fprintln(out, "Confirm final pointer movement on both pairs. Missing release evidence blocks new input on all four devices.")
			}
			x, _ := q.Allocation.ExchangeFor(*q.Group)
			for i, g := range x.Before {
				fmt.Fprintf(out, "Source %s / target %s -> %s\n", g.Source, g.Target, x.After[i].Target)
			}
			fmt.Fprintln(out, "All four devices must approve. Rollback cancels an uncommitted exchange only.")
		} else if q.Intent == "multi-group" {
			if !review.Group.MultipleGroups {
				return 1
			}
			fmt.Fprintf(out, "Two independent input pairs on coordination port %d. No cross-pair grants.\n", q.Allocation.Port)
			for _, g := range q.Allocation.Groups {
				fmt.Fprintf(out, "Group %s generation %d / %s -> %s\n", g.ID, g.Generation, g.Source, g.Target)
			}
		} else if q.Intent == "skip-positions" {
			if !review.Group.SkipPositions || !review.Group.EntryConfirmation {
				return 1
			}
			if review.Group.BaselineP99Micros == 0 {
				fmt.Fprintln(out, "No p99 baseline. Automatic latency regression detection is unavailable. Collect 100 move runs in entry-confirm first.")
			}
			fmt.Fprintf(out, "Group %s, generation %d. Replace pending moves only. Observed %d runs, %d replaceable moves. Reconnect returns to sequential confirmation.\n", q.Group.Group, q.Group.Expected+1, review.Group.ObservedRuns, review.Group.Replaceable)
		} else if q.Intent == "entry-confirm" {
			if !review.Group.EntryConfirmation {
				return 1
			}
			fmt.Fprintf(out, "Start group %s, generation %d with first-click position confirmation on both PCs. Disconnect to end.\n", q.Group.Group, q.Group.Expected+1)
		} else if q.Intent == "session-v4" {
			fmt.Fprintf(out, "Start real keyboard and mouse sharing over krasis/4 for group %s, generation %d. Disconnect to end.\n", q.Group.Group, q.Group.Expected+1)
			if q.PauseMotion {
				if !review.Group.PauseEligible {
					fmt.Fprintln(out, "Motion pause unavailable. Run a loaded session with motion replacement on this group first. Both PCs need cursor readback and a passing queue latency sample.")
					return 1
				}
				fmt.Fprintln(out, "Motion pause requires approval and cursor readback on both PCs. Otherwise sharing continues without pause. While paused, clicks are canceled and keyboard input ends sharing. After the pointer resumes, check its position before clicking again.")
			}
			if q.ReplaceMotion {
				if q.MotionAddress != "" {
					fmt.Fprintf(out, "Approve one alternate motion address %s:%d on both PCs. Keep the original control connection. Save the address separately only after verified placement and release.\n", q.MotionAddress, q.MotionPort)
				}
				fmt.Fprintln(out, "Combine adjacent moves only with both approvals and cursor readback on the receiving PC. A repaired path may also combine unconfirmed moves. Buttons, drags and keys stay ordered. A new connection starts sequentially.")
				fmt.Fprintln(out, "When supported by both PCs, the sender limits unfinished movement using placement receipts. Invalid or stalled receipts end the session and require verified release before sequential reconnect.")
				fmt.Fprintln(out, "If just the motion connection drops, compatible PCs can restore it on the same port after agreeing on the last applied position. Held keys or buttons and uncertain events require a full release.")
				fmt.Fprintln(out, "On that path, both PCs must support per-click confirmation to check every press. Older v2.1 peers check only the first press after entry.")
			}
			if q.MotionPort != 0 {
				fmt.Fprintf(out, "Optional motion port %d. When both PCs support it, a second connection on this port cancels stalled input and confirms release before reconnecting. If setup fails, both PCs use one krasis/4 connection.\n", q.MotionPort)
			}
		} else if q.Intent == "session" {
			fmt.Fprintf(out, "Start bidirectional strict relative input for group %s, generation %d. Disconnect or safe-stop to end.\n", q.Group.Group, q.Group.Expected+1)
		} else {
			if q.Intent == "upgrade-v4" {
				fmt.Fprintln(out, "Older input modes will be blocked until both PCs approve rollback-v4.")
			}
			if q.Intent == "rollback-v4" {
				fmt.Fprintln(out, "Restore the previous input format. No prior input will be replayed.")
			}
			fmt.Fprintf(out, "Group %s / %s / %s / generation %d -> %d. Devices, routes and permissions unchanged. Input stays stopped.\n", q.Group.Group, review.Group.Schema, review.Group.Phase, q.Group.Expected, q.Group.Expected+1)
		}
	} else if q.Layout != nil {
		fmt.Fprintf(out, "Pair layout change %s, revision %d -> %d. Input stays stopped.\n", q.Layout.ID, q.Revision, q.Revision+1)
		if q.Layout.Restore != 0 {
			fmt.Fprintf(out, "Restore geometry from revision %d.\n", q.Layout.Restore)
		}
	} else if q.Intent == "input" {
		fmt.Fprintln(out, "This starts real keyboard and mouse sharing on the approved pair. Use isolated test desktops only. Disconnect or safe-stop to end.")
	} else {
		fmt.Fprintln(out, "Rehearsal only. Activation suspends legacy input until joint withdrawal. No OS input will start.")
	}
	if b := review.Overlap; b.Enabled() {
		fmt.Fprintf(out, "Local %d–%d%% / remote %d–%d%%\n", b.Local.Start, b.Local.End, b.Remote.Start, b.Remote.End)
	}
	participants := "both PCs"
	if q.Exchange() {
		participants = "all four PCs"
	}
	fmt.Fprintf(out, "Operation %s / revision %d / stage %d / port %d\nLocal display %s -> %s -> remote display %s\nSend %+v\nReceive %+v\nType %s on %s to confirm, or press Enter to cancel.\n", q.Operation, q.Revision, q.Stage, q.Port, q.Review.LocalDisplay, review.Edge, q.Review.RemoteDisplay, q.Review.Send, q.Review.Receive, q.Intent, participants)
	scanner := bufio.NewScanner(in)
	if !scanner.Scan() || scanner.Text() != q.Intent || ctx.Err() != nil {
		fmt.Fprintln(out, "Cancelled before preparation.")
		return 2
	}
	q.Approval = review.Approval
	result, err := call(ctx, q)
	if err == nil {
		switch {
		case q.Group != nil && result.Code == q.Intent+"_done", q.Intent == "layout" && result.Code == "layout_committed", q.Intent == "activate" && result.Code == "activated",
			q.Intent == "withdraw" && result.Code == "withdrawn",
			(q.GroupSession() || q.Intent == "input" || q.Intent == "swap") && result.Code == "input_starting":
			fmt.Fprintln(out, result.Code)
			if result.Code == "input_starting" && q.Group != nil {
				fmt.Fprintln(out, "Start accepted. Check the connection and group-status on each device before using input.")
			}
			return 0
		case result.Code == "blocked":
			fmt.Fprintln(out, "Blocked. Check the local journal and staged review.")
			return 1
		}
	}
	if result.Unconfirmed != "" {
		fmt.Fprintf(out, "Unconfirmed peer %s\n", result.Unconfirmed)
	}
	if q.Exchange() {
		fmt.Fprintln(out, "Check group-status on all four devices. Retry only the same transaction with fresh approvals and matching release evidence. Keep the agents running.")
		return 1
	}
	if q.GroupSession() {
		fmt.Fprintln(out, "Start unconfirmed. Check group-status and release on every participating device before approving a new session.")
		return 1
	}
	fmt.Fprintln(out, "Joint outcome unconfirmed. Inspect pair-status and repeat the same review on both PCs.")
	return 1
}

// Only explicitly supplied, already parsed arguments are considered. Never
// evaluate a shell script or infer a target from the currently selected peer.
func uniqueTarget(t localapi.Trust, alias, fp string) bool {
	found := false
	for _, p := range t.Peers {
		if p.Alias == alias && !p.Revoked {
			if found || p.Fingerprint != fp || !p.AllowInboundControl {
				return false
			}
			found = true
		}
	}
	return found
}
