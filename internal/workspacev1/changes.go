package workspacev1

import (
	"encoding/json"
	"math"
	"time"
)

// Clone copies nested maps as well as grants. Documents contain JSON types only.
func (d Document) Clone() Document {
	data, _ := json.Marshal(d)
	var copy Document
	if json.Unmarshal(data, &copy) != nil {
		panic("unrepresentable workspace document")
	}
	return copy
}

// Rotate accepts a locally reviewed replacement, never a network identity
// claim. Retired keys stay reserved across every device. Approval must be
// explicitly renewed for each authority that is to survive rotation.
func (d Document) Rotate(expected uint64, id, oldKey, newKey string, approved bool) (Document, error) {
	if expected != d.Revision || expected == math.MaxUint64 {
		return Document{}, ErrStale
	}
	dev, ok := d.Devices[id]
	if !approved || !ok || dev.Revoked || dev.Key != oldKey || dev.Generation == math.MaxUint64 || !ValidHex(newKey, 64) {
		return Document{}, ErrDenied
	}
	next := d.Clone()
	next.Revision++
	dev = next.Devices[id]
	dev.Previous = append(dev.Previous, dev.Key)
	dev.Key = newKey
	dev.Generation++
	next.Devices[id] = dev
	for key, s := range next.Spaces {
		retained := s.Grants[:0]
		for _, g := range s.Grants {
			if g.Source != id && g.Target != id {
				retained = append(retained, g)
			}
		}
		s.Grants = retained
		next.Spaces[key] = s
	}
	if err := next.Validate(); err != nil {
		return Document{}, err
	}
	return next, nil
}

// Select needs one acknowledgement of the proposed revision from each
// participant in either workspace. A rejected proposal never mutates d.
func (d Document) Select(expected uint64, target string, acks map[string]uint64) (Document, error) {
	if d.Revision != expected || expected == math.MaxUint64 {
		return Document{}, ErrStale
	}
	if _, ok := d.Spaces[target]; !ok || target == d.Active {
		return Document{}, ErrInvalid
	}
	for _, id := range []string{d.Active, target} {
		for member := range d.Spaces[id].Members {
			if acks[member] != expected+1 {
				return Document{}, ErrDenied
			}
		}
	}
	next := d.Clone()
	next.Active = target
	next.Revision++
	if err := next.Validate(); err != nil {
		return Document{}, err
	}
	return next, nil
}

type Checkpoint struct {
	Workspace, Source, Target, Key, ContentHash, SourceKey string
	Grant, Generation                                      uint64
	Size, Offset                                           int64
	Until                                                  time.Time
}

// Resume never trusts an ID alone. A rotated key needs a separate local
// reapproval after content, destination and the new grant are reviewed.
func (d Document) Resume(cp Checkpoint, now time.Time, hash string, reapproved bool) (Checkpoint, error) {
	g, ok := d.grant(cp.Source, cp.Target)
	dev := d.Devices[cp.Target]
	if cp.Source != d.Local || cp.SourceKey != d.Devices[d.Local].Key || !ok || !g.Files || cp.Workspace != d.Active || !ValidHex(hash, 64) || cp.ContentHash != hash ||
		cp.Grant == 0 || cp.Generation == 0 || cp.Size < 0 || cp.Offset < 0 || cp.Offset > cp.Size || now.IsZero() || !now.Before(cp.Until) {
		return Checkpoint{}, ErrDenied
	}
	if cp.Generation == dev.Generation && cp.Key == dev.Key && cp.Grant == g.Revision {
		return cp, nil
	}
	if !reapproved || dev.Generation != cp.Generation+1 || g.Revision <= cp.Grant || len(dev.Previous) == 0 || dev.Previous[len(dev.Previous)-1] != cp.Key {
		return Checkpoint{}, ErrDenied
	}
	cp.Key, cp.Generation, cp.Grant = dev.Key, dev.Generation, g.Revision
	return cp, nil
}
