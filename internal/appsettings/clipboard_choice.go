package appsettings

// The last confirmed persistent choice is a UI hint only. It never enables
// sharing, grants input, or restores a temporary session after restart.
func ClipboardChoice(base, peer string) string {
	if !validGroupPeer(peer) {
		return ""
	}
	var value string
	if read(base, "clipboard-choice-"+peer+".json", &value) != nil {
		return ""
	}
	switch value {
	case "text", "images", "all":
		return value
	}
	return ""
}

func RememberClipboardChoice(base, peer, action string) error {
	scope := map[string]string{"ENABLE_TEXT": "text", "ENABLE_IMAGES": "images", "ENABLE": "all"}[action]
	if scope == "" || !validGroupPeer(peer) {
		return errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	return write(base, "clipboard-choice-"+peer+".json", scope)
}
