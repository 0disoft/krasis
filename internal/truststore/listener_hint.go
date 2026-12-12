package truststore

import (
	"io"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/transport"
)

// ListenerHint is a best-effort local cache, separate from the v1 profile.
// The digest includes the address, port, adapter identity and network prefix.
func (store *Store) ListenerHint(alias string, p ConnectionProfile, save *[32]byte) ([32]byte, error) {
	var hint [32]byte
	doc, dir, release, err := store.openLocked(false)
	if err != nil {
		return hint, err
	}
	defer release()
	peer, err := resolveConnectionPeer(doc, alias)
	if err != nil {
		return hint, err
	}
	if peer.Role != transport.AuthenticatedPeerConnector || peer.Fingerprint != p.Fingerprint {
		return hint, ErrPeerNotFound
	}
	current, err := readConnection(dir, peer.Fingerprint)
	if err != nil {
		return hint, err
	}
	if current.Address != p.Address {
		return hint, ErrConnectionChanged
	}
	name := "listener-adapter-" + peer.Fingerprint + ".sha256"
	if save != nil {
		return *save, writeConnectionFile(dir, name, save[:])
	}
	file, err := dir.Open(name)
	if err != nil {
		return hint, err
	}
	defer file.Close()
	if err = peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return hint, err
	}
	data, err := io.ReadAll(io.LimitReader(file, 33))
	if err != nil {
		return hint, err
	}
	if len(data) != len(hint) {
		return hint, io.ErrUnexpectedEOF
	}
	copy(hint[:], data)
	return hint, nil
}
