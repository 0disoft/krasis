package localapi

import (
	"context"
	"strconv"
	"strings"
)

const (
	workspaceStatusQueryPrefix = "workspaceInput="
	workspaceStatusLatest      = 6
)

func workspaceStatusVersion(query string) int {
	raw, ok := strings.CutPrefix(query, workspaceStatusQueryPrefix)
	version, err := strconv.Atoi(raw)
	if !ok || err != nil || version < 1 || version > workspaceStatusLatest || strconv.Itoa(version) != raw {
		return 0
	}
	return version
}

func workspaceStatusReader(source any, version int) func(context.Context) (Status, error) {
	switch version {
	case 1:
		if status, ok := source.(interface {
			WorkspaceStatus(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatus
		}
	case 2:
		if status, ok := source.(interface {
			WorkspaceStatusV2(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatusV2
		}
	case 3:
		if status, ok := source.(interface {
			WorkspaceStatusV3(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatusV3
		}
	case 4:
		if status, ok := source.(interface {
			WorkspaceStatusV4(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatusV4
		}
	case 5:
		if status, ok := source.(interface {
			WorkspaceStatusV5(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatusV5
		}
	case 6:
		if status, ok := source.(interface {
			WorkspaceStatusV6(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatusV6
		}
	}
	return nil
}

// ReadWorkspaceStatus selects the newest projection exposed by the caller's
// client. A client without opt-in projections still reads standard status.
func ReadWorkspaceStatus(ctx context.Context, client interface {
	Status(context.Context) (Status, error)
}) (Status, error) {
	for version := workspaceStatusLatest; version >= 1; version-- {
		if read := workspaceStatusReader(client, version); read != nil {
			return read(ctx)
		}
	}
	return client.Status(ctx)
}

// Existing agents can answer an unrecognized opt-in query with standard
// status. Fall back only after such a successful response.
func (client *Client) readWorkspaceStatus(ctx context.Context, version int) (Status, error) {
	for {
		value, err := client.readStatus(ctx, "/v1/status?"+workspaceStatusQueryPrefix+strconv.Itoa(version))
		if err != nil || value.WorkspaceInput != nil || value.InputSwitch != nil || version == 1 {
			return value, err
		}
		version--
	}
}
