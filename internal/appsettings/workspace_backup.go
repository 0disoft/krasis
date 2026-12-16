package appsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	return p, write(base, workspaceBackupName, p)
}
func RestoreWorkspace(base, expected, reviewed string) (WorkspaceProfiles, error) {
	return updateWorkspaceProfiles(base, func(p *WorkspaceProfiles) error {
		if expected == "" || expected != ProfileDigest(*p) {
			return ErrInvalidWorkspaceProfile
		}
		backup, err := ReadWorkspaceBackup(base)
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
