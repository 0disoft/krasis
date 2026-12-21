//go:build workspace_preview && (linux || windows)

// Command krasis-cutover is an isolated, interactive rehearsal client.
// It has no implicit control directory and never starts the desktop agent.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stderr))
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) int {
	if len(args) != 2 || !filepath.IsAbs(args[0]) {
		fmt.Fprintln(out, "Usage: krasis-cutover ABSOLUTE_CONTROL_DIR REVIEW.json")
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
	return confirm(ctx, client.Cutover, q, in, out)
}

func confirm(ctx context.Context, call func(context.Context, localapi.CutoverRequest) (localapi.CutoverResult, error), q localapi.CutoverRequest, in io.Reader, out io.Writer) int {
	review, err := call(ctx, q)
	if err == nil {
		switch review.Code {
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
	if q.Layout != nil {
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
	fmt.Fprintf(out, "Operation %s / revision %d / stage %d / port %d\nLocal display %s -> %s -> remote display %s\nSend %+v\nReceive %+v\nType %s on both PCs to confirm, or press Enter to cancel.\n", q.Operation, q.Revision, q.Stage, q.Port, q.Review.LocalDisplay, review.Edge, q.Review.RemoteDisplay, q.Review.Send, q.Review.Receive, q.Intent)
	scanner := bufio.NewScanner(in)
	if !scanner.Scan() || scanner.Text() != q.Intent || ctx.Err() != nil {
		fmt.Fprintln(out, "Cancelled before preparation.")
		return 2
	}
	q.Approval = review.Approval
	result, err := call(ctx, q)
	if err == nil {
		switch {
		case q.Intent == "layout" && result.Code == "layout_committed", q.Intent == "activate" && result.Code == "activated",
			q.Intent == "withdraw" && result.Code == "withdrawn",
			q.Intent == "input" && result.Code == "input_starting":
			fmt.Fprintln(out, result.Code)
			return 0
		case result.Code == "blocked":
			fmt.Fprintln(out, "Blocked. Check the local journal and staged review.")
			return 1
		}
	}
	fmt.Fprintln(out, "Joint outcome unconfirmed. Inspect pair-status and repeat the same review on both PCs.")
	return 1
}
