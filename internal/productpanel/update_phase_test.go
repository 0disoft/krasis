package productpanel

import "testing"

func TestUpdatePhaseKeepsInstallationAndResumeEvidenceSeparate(t *testing.T) {
	for _, tt := range []struct {
		name, installerState, legacyStage, legacyOutcome, code, phase string
	}{
		{name: "checking", installerState: "CHECKING", phase: "CHECKING"},
		{name: "download", installerState: "DOWNLOADING", phase: "DOWNLOADING"},
		{name: "Windows deferred apply", installerState: "READY", legacyStage: "WAITING_SAFE_APPLY", phase: "WAITING_SAFE_APPLY"},
		{name: "APT deferred restart", installerState: "WAITING_SAFE", legacyStage: "WAITING_SAFE_RESTART", phase: "WAITING_SAFE_RESTART"},
		{name: "active install over older success", installerState: "APPLYING", legacyStage: "INSTALLING", legacyOutcome: "RECONNECTED", phase: "INSTALLING"},
		{name: "restart", installerState: "RESTARTING", legacyStage: "RESTARTING", phase: "RESTARTING"},
		{name: "locked desktop", code: "desktop_recovery_waiting", legacyOutcome: "VERIFYING_AGENT", phase: "WAITING_DESKTOP"},
		{name: "verification over a background check", installerState: "CHECKING", legacyOutcome: "VERIFYING_AGENT", phase: "VERIFYING_AGENT"},
		{name: "unverified agent", legacyOutcome: "AGENT_UNVERIFIED", phase: "AGENT_UNVERIFIED"},
		{name: "permission on this PC", legacyOutcome: "WAITING_PERMISSION_LOCAL", phase: "WAITING_PERMISSION_LOCAL"},
		{name: "permission on peer", legacyOutcome: "WAITING_PERMISSION_PEER", phase: "WAITING_PERMISSION_PEER"},
		{name: "expired on peer", legacyOutcome: "PERMISSION_EXPIRED_PEER", phase: "PERMISSION_EXPIRED_PEER"},
		{name: "reconnecting", legacyOutcome: "RECONNECTING", phase: "RECONNECTING"},
		{name: "new approval failure over cached reconnect", installerState: "INSTALL_FAILED", legacyOutcome: "RECONNECTED", phase: "FAILED"},
		{name: "new cancellation over cached reconnect", installerState: "CANCELLED", legacyOutcome: "RECONNECTED", phase: "CANCELLED"},
		{name: "verified reconnect", legacyOutcome: "RECONNECTED", phase: "RECONNECTED"},
		{name: "no automatic reconnect after manual stop", legacyOutcome: "NO_SAVED_CONNECTION", phase: "NO_SAVED_CONNECTION"},
		{name: "package failure", installerState: "FAILED", phase: "FAILED"},
		{name: "Windows install failure", installerState: "INSTALL_FAILED", phase: "FAILED"},
		{name: "cancelled", installerState: "CANCELLED", phase: "CANCELLED"},
		{name: "routine version check has no replacement outcome", installerState: "CURRENT"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			value := BridgeSnapshot{State: "CONNECTED", Code: tt.code, UpdateStage: tt.legacyStage, UpdateOutcome: tt.legacyOutcome}
			got := value.WithUpdatePhase(tt.installerState)
			if got.UpdatePhase != tt.phase || got.UpdateStage != value.UpdateStage || got.UpdateOutcome != value.UpdateOutcome || got.State != value.State || got.Code != value.Code {
				t.Fatalf("phase = %q, want %q, or projection modified source status: %+v", got.UpdatePhase, tt.phase, got)
			}
		})
	}
}
