package productlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"time"

	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/installationdiag"
	"github.com/0disoft/krasis/internal/logindiag"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

const ExportName = "support-latest.json"

type exportEvent struct {
	Time          string             `json:"time"`
	Code          string             `json:"code"`
	Build         string             `json:"build,omitempty"`
	BuildDirty    bool               `json:"buildDirty,omitempty"`
	Run           string             `json:"run,omitempty"`
	Connection    string             `json:"connection,omitempty"`
	Sequence      uint64             `json:"sequence,omitempty"`
	ElapsedMicros int64              `json:"elapsedMicros,omitempty"`
	Boundary      *BoundarySummary   `json:"boundary,omitempty"`
	Injection     *InjectionFailure  `json:"injection,omitempty"`
	Retry         *RetrySummary      `json:"retry,omitempty"`
	Runtime       *RuntimeSummary    `json:"runtime,omitempty"`
	GCTrail       *GCTrail           `json:"gcTrail,omitempty"`
	Handoff       *handoff.Summary   `json:"handoff,omitempty"`
	SessionEnd    *SessionEndSummary `json:"sessionEnd,omitempty"`
	WiFi          *WiFiSummary       `json:"wifi,omitempty"`
	Dial          *DialSummary       `json:"dial,omitempty"`
}

type exportLog struct {
	Source     string        `json:"source"`
	Incomplete bool          `json:"incomplete"`
	Events     []exportEvent `json:"events"`
}

// Export saves a bounded, sanitized snapshot, replacing only the previous support
// snapshot. It does not start the agent, inspect credentials, or upload anything.
func Export(localAppData string) (string, error) {
	paths, err := productidentity.ResolveWindowsPaths(localAppData)
	if err != nil {
		return "", err
	}
	dir, err := productidentity.PrepareDiagnostics(localAppData)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if err = exportTo(dir); err != nil {
		return "", err
	}
	return filepath.Join(paths.Diagnostics, ExportName), nil
}

func exportTo(dir *securefs.Directory) error {
	return exportToNamed(dir, ExportName, false)
}

// PeerSnapshot returns a sanitized response without writing to local collection history.
func PeerSnapshot(base string) ([]byte, error) {
	dir, err := productidentity.PrepareDiagnostics(base)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	data, err := json.Marshal(collectSupport(dir))
	if err != nil {
		return nil, err
	}
	return SanitizeSupport(data)
}

type supportDocument struct {
	Schema                       string                    `json:"schema"`
	Created                      string                    `json:"created"`
	Scope                        string                    `json:"scope"`
	Logs                         []exportLog               `json:"logs"`
	Installation                 *installationdiag.Summary `json:"installation,omitempty"`
	InstallationIncomplete       bool                      `json:"installationIncomplete,omitempty"`
	Recovery                     *RecoverySummary          `json:"recovery,omitempty"`
	RecoveryIncomplete           bool                      `json:"recoveryIncomplete,omitempty"`
	Cleanup                      *CleanupSummary           `json:"cleanup,omitempty"`
	CleanupIncomplete            bool                      `json:"cleanupIncomplete,omitempty"`
	LoginConfiguration           *logindiag.Summary        `json:"loginConfiguration,omitempty"`
	LoginConfigurationIncomplete bool                      `json:"loginConfigurationIncomplete,omitempty"`
	LoginRuntime                 *logindiag.Runtime        `json:"loginRuntime,omitempty"`
	LoginRuntimeIncomplete       bool                      `json:"loginRuntimeIncomplete,omitempty"`
	InputHealth                  *InputHealthSummary       `json:"inputHealth,omitempty"`
	InputHealthIncomplete        bool                      `json:"inputHealthIncomplete,omitempty"`
}

func collectSupport(dir *securefs.Directory) supportDocument {
	logs := make([]exportLog, 0, 4)
	for _, name := range []string{"agent.previous.jsonl", "agent.jsonl", "control.previous.jsonl", "control.jsonl"} {
		log := exportLog{Source: name, Incomplete: true, Events: []exportEvent{}}
		if f, err := dir.Open(name); err == nil {
			log = sanitizeLog(name, f)
			if f.Close() != nil {
				log.Incomplete = true
			}
		}
		logs = append(logs, log)
	}
	installation, receiptErr := readInstallationReceipt(dir)
	recovery, recoveryErr := readRecoveryReceipt(dir)
	cleanup, cleanupErr := readCleanupReceipt(dir)
	loginConfiguration, loginErr := readLoginConfigurationReceipt(dir)
	loginRuntime, runtimeErr := readLoginRuntime()
	inputHealth, healthErr := readInputHealth(dir)
	return supportDocument{
		Schema: "krasis.support/v1", Created: time.Now().UTC().Format(time.RFC3339),
		Scope: "Event history only; not a live agent status or complete crash report.", Logs: logs,
		Installation: installation, InstallationIncomplete: receiptErr != nil,
		Recovery: recovery, RecoveryIncomplete: recoveryErr != nil,
		Cleanup: cleanup, CleanupIncomplete: cleanupErr != nil,
		LoginConfiguration: loginConfiguration, LoginConfigurationIncomplete: loginErr != nil,
		LoginRuntime: loginRuntime, LoginRuntimeIncomplete: runtimeErr != nil,
		InputHealth: inputHealth, InputHealthIncomplete: healthErr != nil,
	}
}

func exportToNamed(dir *securefs.Directory, name string, immutable bool) error {
	document := collectSupport(dir)
	f, temp, err := dir.CreateTemporary(".support-", 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(temp)
	defer f.Close()
	if err = peercredentials.ProtectSecurityFileHandle(f); err != nil {
		return err
	}
	if err = json.NewEncoder(f).Encode(document); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if immutable {
		return dir.PromoteNoReplace(temp, name)
	}
	return dir.Replace(temp, name)
}

func sanitizeLog(name string, r io.Reader) exportLog {
	result := exportLog{Source: name, Events: []exportEvent{}}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		result.Incomplete = true
		return result
	}
	// Concurrent logging may leave an unfinished last record. Never export it.
	if len(data) > 0 && data[len(data)-1] != '\n' {
		result.Incomplete = true
		if last := bytes.LastIndexByte(data, '\n'); last >= 0 {
			data = data[:last+1]
		} else {
			data = nil
		}
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	// GC trails contain at most 64 numeric windows. Other record kinds keep
	// their original 4 KiB limit; the outer file limit remains unchanged.
	scanner.Buffer(make([]byte, 1024), maxLogRecordBytes)
	for scanner.Scan() {
		var input record
		if json.Unmarshal(scanner.Bytes(), &input) != nil {
			result.Incomplete = true
			continue
		}
		event, ok := sanitizeRecord(input, len(scanner.Bytes()))
		if !ok {
			result.Incomplete = true
			continue
		}
		result.Events = append(result.Events, event)
	}
	if scanner.Err() != nil {
		result.Incomplete = true
	}
	return result
}
