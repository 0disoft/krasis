package appsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"

	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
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
	return backupWorkspace(base, expected, stageSetting)
}

func backupWorkspace(base, expected string, stage func(*securefs.Directory, any) (string, error)) (WorkspaceProfiles, error) {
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
	if len(previous) > 0 && ProfileDigest(previous[0]) == expected {
		return p, nil
	}
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	defer dir.Close()
	// Reserve and sync all content before replacing anything. A full disk
	// during staging must not evict even the oldest retained snapshot.
	primary, err := stage(dir, p)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	defer dir.Remove(primary)
	if len(previous) == 0 {
		return p, dir.Replace(primary, workspaceBackupName)
	}
	// A restored snapshot becomes primary again. Count only distinct older
	// snapshots toward the limit and leave previous intact for rollback.
	older := make([]WorkspaceProfiles, 0, 4)
	for _, snapshot := range previous {
		if ProfileDigest(snapshot) != expected {
			older = append(older, snapshot)
			if len(older) == 4 {
				break
			}
		}
	}
	history, err := stage(dir, older)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	defer dir.Remove(history)
	rollback, err := stage(dir, previous[1:])
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	defer dir.Remove(rollback)
	if err := dir.Replace(history, workspaceHistoryName); err != nil {
		return WorkspaceProfiles{}, err
	}
	if err := dir.Replace(primary, workspaceBackupName); err != nil {
		return WorkspaceProfiles{}, errors.Join(err, dir.Replace(rollback, workspaceHistoryName))
	}
	return p, nil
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
