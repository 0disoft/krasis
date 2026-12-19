package peerupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// The restricted marker is deliberately not the peer fingerprint. Older
// readers require identical markers and therefore never grant extra formats.
func restrictedMarker(peer, scope string) string {
	digest := sha256.Sum256([]byte("krasis/clipboard/" + scope + "/" + peer))
	return hex.EncodeToString(digest[:])
}

const clipboardUndo = "clipboard-selection.undo"

var clipboardSettings = [...]string{"clipboard-peer.txt", "clipboard-media-peer.txt", "clipboard-files-peer.txt"}

// The three markers remain readable by older agents. Keep their previous
// values until all renames commit. A nil value means the file was absent.
func (m *Manager) persistClipboardSelection(peer string, write func(string, string) error) error {
	if err := m.recoverClipboardSelection(); err != nil {
		return err
	}
	if m.generation < clipboardImageGeneration {
		return write(clipboardSettings[0], peer)
	}
	count := 2
	if m.generation >= clipboardFilesGeneration {
		count = 3
	}
	previous := make([]*string, count)
	for i, name := range clipboardSettings[:count] {
		value, err := m.clipboardMarker(name)
		if err != nil {
			return err
		}
		previous[i] = value
	}
	undo, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	if err := m.writeClipboardSetting(clipboardUndo, string(undo)); err != nil {
		return err
	}
	for _, name := range clipboardSettings[:count] {
		if err := write(name, peer); err != nil {
			return errors.Join(err, m.restoreClipboardSelection(previous))
		}
	}
	if err := m.root.Remove(clipboardUndo); err != nil {
		return errors.Join(err, m.restoreClipboardSelection(previous))
	}
	return nil
}

func (m *Manager) clipboardMarker(name string) (*string, error) {
	f, err := m.root.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, 65))
	if err := errors.Join(readErr, f.Close()); err != nil {
		return nil, err
	}
	// The reader treats an invalid legacy media/files marker as no consent.
	value := string(data)
	if !validID(value, 64) {
		value = ""
	}
	return &value, nil
}

func (m *Manager) recoverClipboardSelection() error {
	f, err := m.root.Open(clipboardUndo)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, 513))
	if err := errors.Join(readErr, f.Close()); err != nil {
		return err
	}
	var previous []*string
	if len(data) > 512 || json.Unmarshal(data, &previous) != nil || len(previous) < 2 || len(previous) > len(clipboardSettings) {
		return fmt.Errorf("invalid clipboard selection undo: %w", ErrDenied)
	}
	for _, value := range previous {
		if value != nil && *value != "" && !validID(*value, 64) {
			return ErrDenied
		}
	}
	return m.restoreClipboardSelection(previous)
}

func (m *Manager) restoreClipboardSelection(previous []*string) error {
	var result error
	for i, value := range previous {
		name := clipboardSettings[i]
		current, err := m.clipboardMarker(name)
		if err == nil && (current == nil && value == nil || current != nil && value != nil && *current == *value) {
			continue // In particular, leave unchanged read-only markers alone.
		}
		if value == nil {
			if err := m.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				result = errors.Join(result, err)
			}
		} else if err := m.writeClipboardSetting(name, *value); err != nil {
			result = errors.Join(result, err)
		}
	}
	if result != nil {
		return fmt.Errorf("restore clipboard selection: %w", result)
	}
	return m.root.Remove(clipboardUndo)
}
