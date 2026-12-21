package productcli

import (
	"context"
	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	"strconv"
)

func parseMigration(args []string) (v1.Request, error) {
	var r v1.Request
	if len(args) == 1 && (args[0] == "check" || args[0] == "pair-status" || args[0] == "status") {
		r.Action = args[0]
	}
	if len(args) == 2 && args[0] == "status" && args[1] != "" {
		r.Action = "status"
		r.Operation = args[1]
	}
	if len(args) == 2 && args[0] == "layout-preview" || len(args) == 4 && args[0] == "stage" || len(args) == 3 && args[0] == "rollback" {
		rev, err := strconv.ParseUint(args[1], 10, 64)
		if err == nil && strconv.FormatUint(rev, 10) == args[1] {
			r.Action, r.Expected = args[0], rev
			if len(args) > 2 {
				r.Operation = args[2]
			}
			if len(args) == 4 {
				r.Plan = args[3]
			}
		}
	}
	if !r.Valid() {
		return r, usageError("migration requires check, pair-status, layout-preview REV, status [OP], stage REV OP PLAN or rollback REV OP")
	}
	return r, nil
}
func dispatchMigration(ctx context.Context, client apiClient, args []string) (any, int, error) {
	r, err := parseMigration(args)
	if err != nil {
		return nil, ExitUsage, err
	}
	m, ok := client.(interface {
		Migration(context.Context, v1.Request) (v1.Report, error)
	})
	if !ok {
		return nil, ExitTransport, localapi.ErrProtocol
	}
	result, err := m.Migration(ctx, r)
	switch result.Code {
	case "layout_checked", "pair_none", "pair_prepared", "pair_committed", "pair_release_pending", "pair_retired", "previous_stage", "previous_rollback", "checked", "staged", "rolled_back", "empty":
		return result, ExitOK, err
	}
	return result, ExitUnsafeState, err
}
