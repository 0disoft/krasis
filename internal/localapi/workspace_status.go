package localapi

import (
	"context"
	"strconv"
	"strings"
)

const (
	workspaceStatusQueryPrefix = "workspaceInput="
	workspaceStatusHeader      = "X-Krasis-Workspace-Input"
)

// WorkspaceProjection describes the fields allowed on an opt-in status reply.
// Zero is reserved for standard status, including unrecognized queries.
type WorkspaceProjection struct {
	Features, Placement, Overlap, Presence, InputSwitch, CapturePhase, ActiveFingerprint bool
}

var workspaceProjections = [...]WorkspaceProjection{
	0: {},
	1: {},
	2: {Features: true},
	3: {Features: true, Placement: true},
	4: {Features: true, Placement: true, Overlap: true},
	5: {Features: true, Placement: true, Overlap: true, Presence: true},
	6: {Features: true, Placement: true, Overlap: true, Presence: true, InputSwitch: true},
	7: {Features: true, Placement: true, Overlap: true, Presence: true, InputSwitch: true, CapturePhase: true},
	8: {Features: true, Placement: true, Overlap: true, Presence: true, InputSwitch: true, CapturePhase: true, ActiveFingerprint: true},
}

const workspaceStatusLatest = len(workspaceProjections) - 1

func WorkspaceProjectionFor(version int) (WorkspaceProjection, bool) {
	if version < 1 || version > workspaceStatusLatest {
		return WorkspaceProjection{}, false
	}
	return workspaceProjections[version], true
}

func workspaceStatusVersion(query string) int {
	raw, ok := strings.CutPrefix(query, workspaceStatusQueryPrefix)
	version, err := strconv.Atoi(raw)
	if !ok || err != nil || version < 1 || version > workspaceStatusLatest || strconv.Itoa(version) != raw {
		return 0
	}
	return version
}

func workspaceStatusReader(source any, version int) func(context.Context) (Status, error) {
	if _, ok := WorkspaceProjectionFor(version); !ok {
		return nil
	}
	if reader, ok := source.(interface {
		WorkspaceStatusFor(context.Context, int) (Status, error)
	}); ok {
		return func(ctx context.Context) (Status, error) { return reader.WorkspaceStatusFor(ctx, version) }
	}
	// Compatibility for implementations that expose only individual versions.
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
	case 8:
		if status, ok := source.(interface {
			WorkspaceStatusV8(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatusV8
		}
	case 7:
		if status, ok := source.(interface {
			WorkspaceStatusV7(context.Context) (Status, error)
		}); ok {
			return status.WorkspaceStatusV7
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

// WorkspaceStatusFor keeps the versioned entry points as compatibility shims.
// Legacy agents signal unsupported queries with a successful standard status.
// Acknowledged projections can legitimately lack optional metadata.
func (client *Client) WorkspaceStatusFor(ctx context.Context, version int) (Status, error) {
	if _, ok := WorkspaceProjectionFor(version); !ok {
		return Status{}, ErrProtocol
	}
	for {
		var value Status
		var ack string
		requested := strconv.Itoa(version)
		err := client.requestWithAck(ctx, "GET", "/v1/status?"+workspaceStatusQueryPrefix+requested, nil, &value, nil, maxResponseBytes, &ack)
		if err != nil {
			return value, err
		}
		if value.SchemaVersion != StatusSchemaVersion || (ack != "" && ack != "0" && ack != requested) {
			return Status{}, ErrProtocol
		}
		if ack == requested || value.WorkspaceInput != nil || value.InputSwitch != nil || version == 1 {
			return value, nil
		}
		version--
	}
}
