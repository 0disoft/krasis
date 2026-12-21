package labcli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/lab"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func runSplit(ctx context.Context, args []string, out, stderr io.Writer, platform lab.Platform) int {
	if args[0] == "split-screens" {
		if len(args) != 1 {
			return exitUsage
		}
		discover, ok := platform.(interface {
			SplitScreens(context.Context) ([]v1.Screen, error)
		})
		if !ok {
			return exitUnsupported
		}
		screens, err := discover.SplitScreens(ctx)
		if err != nil {
			fmt.Fprintln(stderr, "Display discovery unavailable:", err)
			return exitRuntime
		}
		if json.NewEncoder(out).Encode(screens) != nil {
			return exitRuntime
		}
		return exitSuccess
	}
	if len(args) != 5 {
		return exitUsage
	}
	file, err := os.Open(args[1])
	if err != nil {
		return exitRuntime
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 65537))
	decoder.DisallowUnknownFields()
	var draft v1.Split
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 || decoder.Decode(&draft) != nil || decoder.Decode(new(any)) != io.EOF {
		return exitUsage
	}
	var nums [3]int32
	for i, s := range args[2:] {
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return exitUsage
		}
		nums[i] = int32(n)
	}
	if nums[0] < 1 || int(nums[0]) > len(draft.Segments) {
		return exitUsage
	}
	draft.Segments[nums[0]-1].Route.From.Span = control.EdgeSpan{Start: nums[1], End: nums[2]}
	edited, err := draft.Edit(draft.Revision, draft.Segments)
	if err != nil {
		fmt.Fprintln(stderr, "Invalid or overlapping screen segments.")
		return exitUsage
	}
	if json.NewEncoder(out).Encode(edited) != nil {
		return exitRuntime
	}
	return exitSuccess
}
