package productlog

import (
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/securefs"
)

const inputHealthName = "input-health-latest.json"

// Local UI observation; not permission, live service status or install outcome.
type InputHealthSummary struct {
	Time       string `json:"time"`
	State      string `json:"state"`
	Stage      string `json:"stage"`
	Win32Error uint32 `json:"win32Error"`
	Win32Known bool   `json:"win32Known"`
}

func (v InputHealthSummary) valid() bool {
	if _, err := time.Parse(time.RFC3339Nano, v.Time); err != nil {
		return false
	}
	switch v.State {
	case "READY", "UNKNOWN", "PENDING", "NOT_INSTALLED", "UPDATE_REQUIRED", "SERVICE_STOPPED", "SERVICE_RECOVERY_REQUIRED":
	default:
		return false
	}
	switch v.Stage {
	case "complete", "transaction", "bundle_read", "installation", "installation_close", "agent_launch", "service_manager", "service_query", "service_missing", "service_state", "service_record", "service_identity", "service_recovery":
	default:
		return false
	}
	return v.Win32Known && v.Win32Error != 0 || !v.Win32Known && v.Win32Error == 0
}
func SaveInputHealth(base string, value InputHealthSummary) error {
	if !value.valid() {
		return errors.New("invalid input health observation")
	}
	return saveDiagnosticReceipt(base, ".input-health-", inputHealthName, value)
}
func readInputHealth(dir *securefs.Directory) (*InputHealthSummary, error) {
	return readDiagnosticReceipt(dir, inputHealthName, 2048, InputHealthSummary.valid, "invalid input health observation")
}
