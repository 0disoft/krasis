package peerupdate

import (
	"context"
	"path/filepath"
	"slices"
	"time"
)

// FileRetryTarget is all the renderer can select. The desktop picker supplies
// paths independently, and destination rotation never changes this identity.
type FileRetryTarget struct {
	Queue string `json:"queue"`
	Peer  string `json:"peer"`
	ID    string `json:"id"`
}

func ValidFileRetries(targets []FileRetryTarget, paths []string) bool {
	if len(targets) == 0 || len(targets) > MaxQueuedFiles*MaxFileRecipients || len(paths) == 0 || len(paths) > MaxQueuedFiles {
		return false
	}
	ids, peers := map[string]bool{}, map[string]bool{}
	for _, t := range targets {
		if !validID(t.Queue, 32) || !validID(t.Peer, 64) || !validID(t.ID, 32) || ids[t.ID] {
			return false
		}
		ids[t.ID], peers[t.Peer] = true, true
	}
	for _, path := range paths {
		if !ValidQueuedFilePath(path) {
			return false
		}
	}
	return len(peers) <= MaxFileRecipients
}

// RetrySelectedFiles stages a single durable edit. The ordinary worker still
// sends each accepted item sequentially with fresh job and manifest IDs.
func (m *Manager) RetrySelectedFiles(ctx context.Context, targets []FileRetryTarget, paths []string, authorize func(string) func() bool) (string, map[string]string) {
	if m.generation < MultiFileGeneration || !ValidFileRetries(targets, paths) {
		return "invalid_request", nil
	}
	allowed := map[string]func() bool{}
	large := map[string]bool{}
	for _, t := range targets {
		if _, seen := allowed[t.Peer]; seen {
			continue
		}
		check := authorize(t.Peer)
		caps := m.InspectWorkspace(t.Peer, time.Now()).Capabilities
		if caps.DeviceFiles && check() {
			allowed[t.Peer] = check
			large[t.Peer] = m.largeFiles(caps)
		} else {
			allowed[t.Peer] = nil
		}
	}
	sources := map[string]queuedFile{}
	for _, path := range paths {
		if ctx.Err() != nil {
			return "cancelled", nil
		}
		name := filepath.Base(path)
		if _, duplicate := sources[name]; duplicate {
			return "invalid_file", nil
		}
		sources[name] = inspectQueueItem(path)
	}
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.queue
	if f.closed || f.maintenance.Load() || ctx.Err() != nil {
		return "unavailable", nil
	}
	if q.blocked {
		return "queue_unavailable", nil
	}
	if q.busy() || f.preparing || f.out != nil && f.out.active() {
		return "busy", nil
	}
	if len(q.Others) == 0 {
		return "stale_offer", nil
	}
	skipped := map[string]string{}
	wanted := map[string]FileRetryTarget{}
	for _, t := range targets {
		wanted[t.ID] = t
		skipped[t.ID] = "stale_offer"
	}
	// Build copies only for changed destinations. Never mutate f.queue before
	// writeFileQueue has replaced the on-disk record.
	stage := func(queue, peer string, items []queuedFile) (string, []queuedFile) {
		changed := false
		check := allowed[peer]
		permitted := check != nil && check()
		needsLarge := !large[peer] && (fileQueue{Items: items}).extended()
		// Flat sends may contain two different originals with the same
		// basename. Only the individual picker can disambiguate those jobs.
		counts := map[string]int{}
		for _, item := range items {
			counts[item.Name]++
		}
		for i, old := range items {
			t, ok := wanted[old.ID]
			if !ok || t.Queue != queue || t.Peer != peer || !old.retryable() {
				continue
			}
			next, found := sources[old.Name]
			switch {
			case !permitted:
				skipped[old.ID] = "peer_unavailable"
			case needsLarge:
				skipped[old.ID] = "large_required"
			case counts[old.Name] > 1:
				skipped[old.ID] = "invalid_file"
			case !found:
				skipped[old.ID] = "source_changed"
			default:
				next.checkSize(large[peer])
				if code := retrySourceCode(old, next); code != "ok" {
					skipped[old.ID] = code
					continue
				}
				if !changed {
					items = slices.Clone(items)
					changed = true
				}
				next.ID = randomID()
				items[i] = next
				delete(skipped, old.ID)
			}
		}
		if changed {
			queue = randomID()
		}
		return queue, items
	}
	q.ID, q.Items = stage(q.ID, q.Peer, q.Items)
	q.Others = slices.Clone(q.Others)
	for i, d := range q.Others {
		q.Others[i].ID, q.Others[i].Items = stage(d.ID, d.Peer, d.Items)
	}
	if len(skipped) == len(targets) {
		for _, reason := range skipped {
			if reason != "stale_offer" {
				return "retry_skipped", skipped
			}
		}
		return "stale_offer", skipped
	}
	if ctx.Err() != nil {
		return "cancelled", nil
	}
	q.Paused = false
	if !f.saveFileQueue(q) {
		return "queue_unavailable", nil
	}
	return "ok", skipped
}
