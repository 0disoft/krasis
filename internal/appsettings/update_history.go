package appsettings

import (
	"errors"
	"os"
	"slices"
	"time"
)

const updateHistoryName = "update-history-v1.json"
const historyLimit = 20

// Local observations only. No addresses, peer names, credentials or portal handles.
// These records are never consulted when deciding whether to install or resume.
type UpdateEntry struct {
	From      int    `json:"from"`
	To        int    `json:"to"`
	Started   int64  `json:"started"`
	Restarted int64  `json:"restarted,omitempty"`
	Finished  int64  `json:"finished,omitempty"`
	Check     string `json:"check"`
	Install   string `json:"install"`
	Result    string `json:"result"`
	Receiver  string `json:"receiver,omitempty"`
	Capture   string `json:"capture,omitempty"`
}

func (e UpdateEntry) valid() bool {
	return e.From >= 0 && e.From <= 1000000 && e.To > 0 && e.To <= 1000000 && e.Started > 0 && e.Restarted >= 0 && e.Finished >= 0 &&
		slices.Contains([]string{"AUTO", "MANUAL", "UNKNOWN"}, e.Check) &&
		slices.Contains([]string{"IDLE", "NOW", "PACKAGE", "UNKNOWN"}, e.Install) &&
		slices.Contains([]string{"PENDING", "FAILED", "RESTART_FAILED", "VERIFYING_AGENT", "RECONNECTING", "AGENT_UNVERIFIED", "OUTCOME_UNKNOWN", "WAITING_PERMISSION_LOCAL", "WAITING_PERMISSION_PEER", "RECONNECTED", "NO_SAVED_CONNECTION", "NOT_RESUMED", "PERMISSION_EXPIRED", "PERMISSION_EXPIRED_PEER", "SUPERSEDED"}, e.Result) &&
		slices.Contains([]string{"", "READY", "UNAVAILABLE", "EXPIRED", "OFF"}, e.Receiver) &&
		slices.Contains([]string{"", "REUSED", "EXPIRED", "CHANGED", "HELPER", "UNAVAILABLE", "INELIGIBLE"}, e.Capture)
}

func UpdateHistory(base string) ([]UpdateEntry, error) {
	var entries []UpdateEntry
	if err := read(base, updateHistoryName, &entries); errors.Is(err, os.ErrNotExist) {
		return []UpdateEntry{}, nil
	} else if err != nil {
		return nil, err
	}
	if len(entries) > historyLimit || entries == nil {
		return nil, errInvalidDocument
	}
	for _, e := range entries {
		if !e.valid() {
			return nil, errInvalidDocument
		}
	}
	return entries, nil
}

func editUpdates(base string, edit func([]UpdateEntry) []UpdateEntry) error {
	if base == "" {
		return os.ErrInvalid
	}
	// Never compete with pairing or startup changes. The agent and UI may
	// both finish a stage during the same scheduler tick.
	lock, err := lockDocument(base, ".update-history.lock")
	for retry := 0; err != nil && retry < 3; retry++ {
		time.Sleep(5 * time.Millisecond)
		lock, err = lockDocument(base, ".update-history.lock")
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	entries, err := UpdateHistory(base)
	if err != nil {
		return err
	}
	next := edit(entries)
	if next == nil {
		return nil
	}
	if !next[0].valid() {
		return errInvalidDocument
	}
	return write(base, updateHistoryName, next[:min(len(next), historyLimit)])
}

func StartUpdate(base string, from, to int, check, install string) error {
	return editUpdates(base, func(rows []UpdateEntry) []UpdateEntry {
		// A package replacement may be observed on every idle check while files are busy.
		if (install == "PACKAGE" || install == "IDLE" && check == "AUTO") && len(rows) > 0 && rows[0].From == from && rows[0].To == to && rows[0].Result == "PENDING" {
			return nil
		}
		return append([]UpdateEntry{{From: from, To: to, Started: time.Now().UnixMilli(), Check: check, Install: install, Result: "PENDING"}}, rows...)
	})
}

// Replacement launch is the earliest proof of the new app. An older sender
// has no receipt, so never infer how it checked for or applied an update.
func UpdateRestarted(base string, generation int, now time.Time) error {
	return editUpdates(base, func(rows []UpdateEntry) []UpdateEntry {
		if len(rows) == 0 || rows[0].To != generation || rows[0].Result != "PENDING" {
			rows = append([]UpdateEntry{{To: generation, Started: now.UnixMilli(), Check: "UNKNOWN", Install: "UNKNOWN"}}, rows...)
		}
		rows[0].Restarted = now.UnixMilli()
		rows[0].Result = "VERIFYING_AGENT"
		return rows
	})
}

func UpdateResult(base string, generation int, result string, final bool, now time.Time) error {
	return editUpdates(base, func(rows []UpdateEntry) []UpdateEntry {
		if len(rows) == 0 || rows[0].To != generation || rows[0].Finished != 0 {
			return nil
		}
		e := &rows[0]
		failure := result == "FAILED" || result == "RESTART_FAILED"
		if failure != (e.Restarted == 0) || e.Result == result {
			return nil
		}
		e.Result = result
		if final {
			e.Finished = now.UnixMilli()
		}
		return rows
	})
}

func UpdatePermission(base string, generation int, outgoing, receiver bool, result string) error {
	return editUpdates(base, func(rows []UpdateEntry) []UpdateEntry {
		if len(rows) == 0 {
			return nil
		}
		e := &rows[0]
		if outgoing {
			if e.From != generation || e.Result != "PENDING" {
				return nil
			}
		} else if e.To != generation || e.Restarted == 0 || e.Finished != 0 {
			return nil
		}
		if receiver {
			if e.Receiver != "" || time.Since(time.UnixMilli(e.Restarted)) > 3*time.Minute {
				return nil
			}
			e.Receiver = result
		} else {
			if e.Capture == result {
				return nil
			}
			e.Capture = result
		}
		return rows
	})
}
