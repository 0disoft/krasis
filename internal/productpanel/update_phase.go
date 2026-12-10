package productpanel

// WithUpdatePhase projects desktop progress after the native installer and the
// replacement observer have published their snapshots. Keep the source fields
// for existing desktop clients. This projection cannot trigger any operation.
func (v BridgeSnapshot) WithUpdatePhase(installerState string) BridgeSnapshot {
	switch {
	case v.UpdateStage != "":
		v.UpdatePhase = v.UpdateStage
	case v.Code == "desktop_recovery_waiting":
		v.UpdatePhase = "WAITING_DESKTOP"
	case v.UpdateOutcome != "":
		v.UpdatePhase = v.UpdateOutcome
	default:
		switch installerState {
		case "CHECKING", "DOWNLOADING", "CANCELLED":
			v.UpdatePhase = installerState
		case "FAILED", "INSTALL_FAILED":
			v.UpdatePhase = "FAILED"
		}
	}
	return v
}
