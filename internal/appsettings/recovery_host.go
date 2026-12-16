package appsettings

import (
	"errors"
	"os"
	"strings"
)

func validRecoveryHost(host string) bool {
	label, ok := strings.CutSuffix(host, ".local")
	if !ok || len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for _, c := range label {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func RecoveryHost(base, fp string) (string, error) {
	if !validGroupPeer(fp) {
		return "", errInvalidDocument
	}
	var host string
	err := read(base, "recovery-"+fp+".json", &host)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil || host != "" && !validRecoveryHost(host) {
		return "", errInvalidDocument
	}
	return host, nil
}

func SetRecoveryHost(base, fp, host string) (string, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if !validGroupPeer(fp) || host != "" && !validRecoveryHost(host) {
		return "", errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	return host, write(base, "recovery-"+fp+".json", host)
}

// LocalName accepts a single DNS label and never appends a search domain.
func LocalName(host string) string {
	name := strings.TrimSuffix(strings.ToLower(host), ".local") + ".local"
	if !validRecoveryHost(name) {
		return ""
	}
	return name
}
