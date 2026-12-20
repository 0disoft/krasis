package productcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/localapi"
)

type relaunchResult struct {
	DiagnosticSaved *bool  `json:"diagnosticSaved,omitempty"`
	SchemaVersion   string `json:"schemaVersion"`
	Code            string `json:"code"`
	Generation      int    `json:"generation,omitempty"`
	AgentState      string `json:"agentState,omitempty"`
}

func relaunch(deps dependencies) (relaunchResult, int) {
	result := relaunchResult{SchemaVersion: "krasis.cli.relaunch/v1"}
	executable := deps.executable
	if executable == "" {
		executable, _ = os.Executable()
	}
	fallback := ""
	if executable != "" {
		fallback = filepath.Join(filepath.Dir(executable), "krasis.exe")
	}
	record, err := launchrecord.Relaunch(deps.localAppData, fallback, deps.launch)
	if err != nil {
		result.Code = "launch_failed"
		if errors.Is(err, launchrecord.ErrMissing) || errors.Is(err, os.ErrNotExist) {
			result.Code = "launch_record_missing"
		}
		if errors.Is(err, launchrecord.ErrInvalid) {
			result.Code = "launch_record_invalid"
		}
		return result, ExitUnsafeState
	}
	result.Code, result.Generation = "launch_requested", record.Generation
	return result, ExitOK
}

// A responding newer agent is evidence that the recorded UI has fallen
// behind. Never fall back to that UI once the mismatch is established.
func relaunchUpdatedUI(ctx context.Context, deps dependencies, stage func(context.Context, string, int, string, func(string) error) error) (relaunchResult, int, bool) {
	record, err := launchrecord.Load(deps.localAppData)
	if err != nil || deps.openClient == nil {
		return relaunchResult{}, 0, false
	}
	control, err := ResolveControlDirectory(deps.localAppData, "")
	if err != nil {
		return relaunchResult{}, 0, false
	}
	client, err := deps.openClient(control)
	if err != nil {
		return relaunchResult{}, 0, false
	}
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	info, err := client.Runtime(probe)
	cancel()
	if err != nil || info.Generation <= record.Generation {
		return relaunchResult{}, 0, false
	}
	failure := relaunchResult{SchemaVersion: "krasis.cli.relaunch/v1", Code: "launch_failed"}
	if info.Protocol != localapi.AgentProtocol || info.Instance == "" {
		return failure, ExitUnsafeState, true
	}
	start := deps.launch
	if start == nil {
		start = launchrecord.StartAfterInstall
	}
	check, done := context.WithTimeout(ctx, 10*time.Second)
	defer done()
	err = stage(check, deps.localAppData, info.Generation, info.Build, func(path string) error {
		current, e := client.Runtime(check)
		latest, loadErr := launchrecord.Load(deps.localAppData)
		if e != nil || current != info || loadErr != nil || latest.Generation > info.Generation || check.Err() != nil {
			return launchrecord.ErrInvalid
		}
		return start(path)
	})
	if err != nil {
		return failure, ExitUnsafeState, true
	}
	return relaunchResult{SchemaVersion: failure.SchemaVersion, Code: "launch_requested", Generation: info.Generation}, ExitOK, true
}
