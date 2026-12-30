package productlog

import "context"

type updateLoggerKey struct{}

func WithUpdateLogger(ctx context.Context, log *Logger) context.Context {
	return context.WithValue(ctx, updateLoggerKey{}, log)
}

func UpdateEvent(ctx context.Context, code string) {
	log, _ := ctx.Value(updateLoggerKey{}).(*Logger)
	log.Event(code)
}

func init() {
	for _, code := range []string{
		"peer_fault_ui_failed", "peer_fault_ui_requested",
		"update_ui_takeover_failed", "update_ui_runtime_failed", "update_ui_primary",
		"update_agent_ready", "update_startup_available", "update_installer_check",
		"update_parent_exited", "update_elevation_requested", "update_installer_launched",
		"update_installer_returned", "update_agent_launch_check", "update_agent_started",
	} {
		allowed[code] = true
	}
	allowed["workspace_update_recovery_settings_failed"] = true
	allowed["release_check_cancelled"] = true
	allowed["peer_update_receive_expired"] = true
	for _, code := range []string{"peer_update_permission_saved", "peer_update_queued", "peer_update_receive_failed", "peer_update_ready", "peer_update_apply_started", "peer_update_apply_failed", "peer_update_agent_verified", "peer_update_apply_preflight_failed", "peer_update_apply_busy", "peer_update_apply_session_changed", "peer_update_apply_claim_failed"} {
		allowed[code] = true
	}
}
