package appsettings

import (
	"errors"
	"os"
)

// The ceiling never grants consent. Corrupt state blocks new grants.
func ClipboardLimit(base, peer string) string {
	if !validGroupPeer(peer) {
		return ""
	}
	var value string
	err := read(base, "clipboard-limit-"+peer+".json", &value)
	if errors.Is(err, os.ErrNotExist) {
		return "all"
	}
	if err != nil || !validLimit(value) {
		return ""
	}
	return value
}
func validLimit(value string) bool { return value == "text" || value == "images" || value == "all" }
func SetClipboardLimit(base, peer, value string) error {
	if !validGroupPeer(peer) || !validLimit(value) {
		return errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	return write(base, "clipboard-limit-"+peer+".json", value)
}
func AllowsClipboard(limit, action string) bool {
	switch action {
	case "ENABLE_TEXT", "ENABLE_TEXT_SESSION":
		return validLimit(limit)
	case "ENABLE_IMAGES":
		return limit == "all" || limit == "images"
	case "ENABLE":
		return limit == "all"
	}
	return false
}
