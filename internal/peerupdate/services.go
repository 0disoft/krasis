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

func (c *clipboardState) loadConsent(root *os.Root, generation int) error {
	if f, e := root.Open("clipboard-peer.txt"); e == nil {
		data, e := io.ReadAll(io.LimitReader(f, 65))
		f.Close()
		if e != nil || (len(data) > 0 && !validID(string(data), 64)) {
			return ErrDenied
		}
		c.peer = string(data)
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if generation >= 69 && c.peer != "" {
		f, e := root.Open("clipboard-media-peer.txt")
		if e == nil {
			data, readErr := io.ReadAll(io.LimitReader(f, 65))
			_ = f.Close()
			if readErr != nil || len(data) > 64 || string(data) != c.peer {
				c.peer = "" // Old text-only consent cannot grant image sharing.
			} else {
				c.imageAllowed = true
			}
		} else if errors.Is(e, os.ErrNotExist) {
			c.peer = ""
		} else {
			return e
		}
	}
	if generation >= 70 && c.peer != "" {
		f, e := root.Open("clipboard-files-peer.txt")
		if e == nil {
			data, readErr := io.ReadAll(io.LimitReader(f, 65))
			_ = f.Close()
			if readErr != nil || len(data) > 64 || string(data) != c.peer {
				c.peer = "" // Earlier consent did not include files.
			} else {
				c.filesAllowed = true
			}
		} else if errors.Is(e, os.ErrNotExist) {
			c.peer = ""
		} else {
			return e
		}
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
