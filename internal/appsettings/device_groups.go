package appsettings

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

const deviceGroupsName = "device-groups.json"

var ErrInvalidDeviceGroup = errors.New("invalid device group")

// Device groups are local presentation preferences keyed by the authenticated
// fingerprint. The trust store and its permissions are owned separately.
func LoadDeviceGroups(base string) (map[string]string, error) {
	groups := map[string]string{}
	err := read(base, deviceGroupsName, &groups)
	if errors.Is(err, os.ErrNotExist) {
		return groups, nil
	}
	if err != nil {
		return nil, err
	}
	if groups == nil {
		return nil, errInvalidDocument
	}
	for peer, name := range groups {
		if !validGroupPeer(peer) || name == "" || strings.TrimSpace(name) != name || !validGroupName(name) {
			return nil, errInvalidDocument
		}
	}
	return groups, nil
}

func SetDeviceGroup(base, peer, name string) (map[string]string, error) {
	name = strings.TrimSpace(name)
	if !validGroupPeer(peer) || !validGroupName(name) {
		return nil, ErrInvalidDeviceGroup
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	groups, err := LoadDeviceGroups(base)
	if err != nil {
		return nil, err
	}
	if name == "" {
		delete(groups, peer)
	} else {
		groups[peer] = name
	}
	encoded, err := json.Marshal(groups)
	if err != nil {
		return nil, err
	}
	if len(encoded) > settingsMaxBytes {
		return nil, ErrInvalidDeviceGroup
	}
	if err := write(base, deviceGroupsName, groups); err != nil {
		return nil, err
	}
	return groups, nil
}

func validGroupPeer(peer string) bool {
	if len(peer) != 64 || strings.ToLower(peer) != peer {
		return false
	}
	_, err := hex.DecodeString(peer)
	return err == nil
}

func validGroupName(name string) bool {
	return utf8.ValidString(name) && utf8.RuneCountInString(name) <= 48 &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}
