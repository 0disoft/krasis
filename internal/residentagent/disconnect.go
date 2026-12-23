package residentagent

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/transport"
)

var errLocalDisconnect = errors.New("local disconnect requested")
var errMaintenancePause = errors.New("local input paused for maintenance")

// Only the authenticated product connection carries user-stop intent. EOF,
// trust expiry, crashes and lifecycle cancellation keep their existing policy.
type disconnectSource struct {
	agent.ConnectionSource
	beforeAcquire func() error
	beforeReady   func() error
	intent        context.Context
	log           *productlog.Logger
}

func (source *disconnectSource) Next(ctx context.Context) (agent.Connection, error) {
	if source.beforeAcquire != nil {
		if err := source.beforeAcquire(); err != nil {
			return nil, err
		}
	}
	connection, err := source.ConnectionSource.Next(ctx)
	if err != nil || connection == nil {
		return connection, err
	}
	if source.beforeReady != nil {
		if err := source.beforeReady(); err != nil {
			return connection, err // Supervisor owns partial acquisition cleanup.
		}
	}
	if policy, ok := connection.(interface{ KeepAlivePolicy() string }); ok {
		source.log.Event(policy.KeepAlivePolicy())
	}
	if policy, ok := connection.(interface{ ACKPolicy() string }); ok {
		source.log.Event(policy.ACKPolicy())
	}
	return &disconnectConnection{Connection: connection, intent: source.intent, log: source.log}, nil
}

type disconnectConnection struct {
	agent.Connection
	intent context.Context
	log    *productlog.Logger
	once   sync.Once
	err    error
}

func (connection *disconnectConnection) SupportsInputPreparation() bool {
	capability, ok := connection.Connection.(interface{ SupportsInputPreparation() bool })
	return ok && capability.SupportsInputPreparation()
}

func (connection *disconnectConnection) SupportsInputPressure() bool {
	capability, ok := connection.Connection.(interface{ SupportsInputPressure() bool })
	return ok && capability.SupportsInputPressure()
}

func (connection *disconnectConnection) SupportsCursorHeight() bool {
	capability, ok := connection.Connection.(interface{ SupportsCursorHeight() bool })
	return ok && capability.SupportsCursorHeight()
}

func (connection *disconnectConnection) DiagnosticID() string {
	if diagnostic, ok := connection.Connection.(interface{ DiagnosticID() string }); ok {
		return diagnostic.DiagnosticID()
	}
	return ""
}

// Product sessions add this wrapper before the supervisor. Preserve the
// transport's optional, connection-local diagnostic capability through both.
func (connection *disconnectConnection) DiagnosticExchangeTag(sessionID, epoch string) string {
	if connection == nil {
		return ""
	}
	if source, ok := connection.Connection.(interface{ DiagnosticExchangeTag(string, string) string }); ok {
		return source.DiagnosticExchangeTag(sessionID, epoch)
	}
	return ""
}

func (connection *disconnectConnection) SetReadProgressObserver(observer func(int, time.Time)) {
	if source, ok := connection.Connection.(interface{ SetReadProgressObserver(func(int, time.Time)) }); ok {
		source.SetReadProgressObserver(observer)
	}
}

func (connection *disconnectConnection) Close() error {
	connection.once.Do(func() {
		if errors.Is(context.Cause(connection.intent), errLocalDisconnect) {
			// The transport write gate serializes this final frame with any
			// in-flight input. A lost peer must never hold up local release.
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			if err := connection.Connection.WriteFrameContext(ctx, transport.Frame{Kind: transport.MessageDisconnect}); err != nil {
				connection.log.Event("disconnect_notification_failed")
			}
			cancel()
		}
		connection.err = connection.Connection.Close()
	})
	return connection.err
}
