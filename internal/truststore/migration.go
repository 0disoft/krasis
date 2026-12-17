package truststore

import (
	"errors"
	"github.com/0disoft/krasis/internal/control"
)

// MigrationPeer joins records by fingerprint under the same read lock. Aliases
// can be ambiguous. No certificate material or private keys leave the store.
type MigrationPeer struct {
	PeerRecord
	Profile  *ConnectionProfile
	Vertical string
	Overlap  control.EdgeOverlap
}

func (s *Store) MigrationSnapshot() (uint64, []MigrationPeer, error) {
	doc, dir, release, err := s.openReadLocked()
	if errors.Is(err, ErrStoreNotFound) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	defer release()
	result := make([]MigrationPeer, 0, len(doc.Peers))
	for _, p := range doc.Peers {
		v := MigrationPeer{PeerRecord: p}
		if p.RevokedAt == nil {
			profile, e := readConnection(dir, p.Fingerprint)
			if e == nil {
				v.Profile = &profile
				v.Vertical, e = readVertical(dir, p.Fingerprint)
				if e != nil {
					return 0, nil, e
				}
				v.Overlap, e = readOverlap(dir, p.Fingerprint)
				if e != nil {
					return 0, nil, e
				}
			} else if !errors.Is(e, ErrConnectionNotConfigured) {
				return 0, nil, e
			}
		}
		result = append(result, v)
	}
	return doc.Revision, result, nil
}
