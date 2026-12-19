package peerupdate

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
)

// Manager.mu serializes update and directory changes together. Keep that
// transaction boundary when a peer observation changes an outgoing offer.
type updateService struct {
	allowed        map[string]bool
	status         Status
	stagedUntil    time.Time
	out            *offer
	receiving      bool
	packing        bool
	validate       func(io.ReaderAt, int64) (stagedBundle, error)
	deliveredUntil time.Time
}

func newUpdateService() updateService {
	return updateService{allowed: map[string]bool{}, status: Status{State: "IDLE"}}
}

func (u *updateService) loadPermissions(root *os.Root) error {
	f, err := root.Open("permissions.json")
	if err == nil {
		defer f.Close()
		data, readErr := io.ReadAll(io.LimitReader(f, 8193))
		if readErr != nil || len(data) > 8192 || json.Unmarshal(data, &u.allowed) != nil {
			return ErrDenied
		}
		for fp := range u.allowed {
			if !validID(fp, 64) {
				return ErrDenied
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (u *updateService) projectPermissions(s *Status) {
	s.Allowed = []string{}
	for fp, allow := range u.allowed {
		if allow {
			s.Allowed = append(s.Allowed, fp)
		}
	}
}

func readConsentMarker(root *os.Root, index int) (string, error) {
	f, err := root.Open(clipboardSettings[index])
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 65))
	return string(data), err
}

func (c *clipboardState) loadConsent(root *os.Root, generation int) error {
	peer, err := readConsentMarker(root, 0)
	if err != nil {
		return err
	}
	if peer != "" && !validID(peer, 64) {
		return ErrDenied
	}
	c.applySelection("", "", generation)
	if peer == "" || generation < clipboardImageGeneration {
		c.applySelection(peer, "", generation)
		return nil
	}
	media, err := readConsentMarker(root, 1)
	if err != nil {
		return err
	}
	if generation < clipboardFilesGeneration {
		if media == peer {
			c.applySelection(peer, "", generation)
		}
		return nil
	}
	files, err := readConsentMarker(root, 2)
	if err != nil {
		return err
	}
	switch {
	case media == peer && files == peer:
		c.applySelection(peer, "", generation)
	case generation >= clipboardScopeGeneration && files != peer && files == media && files == restrictedMarker(peer, "text"):
		c.applySelection(peer, "text", generation)
	case generation >= clipboardScopeGeneration && files != peer && media == peer && files == restrictedMarker(peer, "images"):
		c.applySelection(peer, "images", generation)
	}
	return nil
}

func (f *deviceFiles) restore(path string, generation int) {
	if generation >= receivedHistoryGeneration {
		f.history.open(path)
	}
	if generation >= FileResumeGeneration {
		f.restoreResumable()
	}
	if generation >= FileQueueGeneration {
		f.restoreFileQueue()
		if generation >= FileBatchGeneration {
			f.restoreFileBatches()
		}
	}
}
