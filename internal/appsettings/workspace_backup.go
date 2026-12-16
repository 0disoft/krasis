package appsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
)

const workspaceBackupName = "workspace-backup-v2.json"

// ProfileDigest identifies only local labels, membership and default choices.
// Pairings, network hints, input leases and clipboard grants are never copied.
func ProfileDigest(p WorkspaceProfiles) string {
	if !p.valid() {
		return ""
	}
	data, err := json.Marshal(p)
	if err != nil || len(data) > workspaceMaxBytes {
		return ""
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func ReadWorkspaceBackup(base string) (WorkspaceProfiles, error) {
	var p WorkspaceProfiles
	if err := read(base, workspaceBackupName, &p); err != nil {
		return WorkspaceProfiles{}, err
	}
	if ProfileDigest(p) == "" {
		return WorkspaceProfiles{}, ErrInvalidWorkspaceProfile
	}
	return p, nil
}

// Backup and restore both compare what was displayed against current disk state.
func BackupWorkspace(base, expected string) (WorkspaceProfiles, error) {
	lock, err := LockPreferences(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	defer lock.Close()
	p, err := LoadWorkspaceProfiles(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	if expected == "" || expected != ProfileDigest(p) {
		return WorkspaceProfiles{}, ErrInvalidWorkspaceProfile
	}
	previous, err := WorkspaceHistory(base)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return WorkspaceProfiles{}, err
	}
	if len(previous) > 0 {
		if ProfileDigest(previous[0]) == expected {
			return p, nil
		}
		if err := write(base, workspaceHistoryName, previous[:min(4, len(previous))]); err != nil {
			return WorkspaceProfiles{}, err
		}
	}
	return p, write(base, workspaceBackupName, p)
}
func RestoreWorkspace(base, expected, reviewed string) (WorkspaceProfiles, error) {
	return updateWorkspaceProfiles(base, func(p *WorkspaceProfiles) error {
		if expected == "" || expected != ProfileDigest(*p) {
			return ErrInvalidWorkspaceProfile
		}
		backup, err := ReviewedBackup(base, reviewed)
		if err != nil {
			return err
		}
		if reviewed == "" || ProfileDigest(backup) != reviewed {
			return ErrInvalidWorkspaceProfile
		}
		*p = backup
		return nil
	})
}

// Keep the current snapshot readable by earlier builds. Write older entries
// first and deduplicate when reading so interruption cannot promote a draft.
const workspaceHistoryName = "workspace-history-v2.json"

func WorkspaceHistory(base string) ([]WorkspaceProfiles, error) {
	current, err := ReadWorkspaceBackup(base)
	if err != nil {
		return nil, err
	}
	result := []WorkspaceProfiles{current}
	seen := map[string]bool{ProfileDigest(current): true}
	var history []WorkspaceProfiles
	if err := read(base, workspaceHistoryName, &history); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return result, nil
		}
		return nil, err
	}
	if len(history) > 4 {
		return nil, ErrInvalidWorkspaceProfile
	}
	for _, p := range history {
		digest := ProfileDigest(p)
		if digest == "" {
			return nil, ErrInvalidWorkspaceProfile
		}
		if !seen[digest] {
			result = append(result, p)
			seen[digest] = true
		}
	}
	return result, nil
}

func ReviewedBackup(base, digest string) (WorkspaceProfiles, error) {
	current, err := ReadWorkspaceBackup(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	if ProfileDigest(current) == digest {
		return current, nil
	}
	history, err := WorkspaceHistory(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	for _, p := range history {
		if ProfileDigest(p) == digest {
			return p, nil
		}
	}
	return WorkspaceProfiles{}, ErrInvalidWorkspaceProfile
}
