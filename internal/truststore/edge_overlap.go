package truststore

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

func overlapFilename(fingerprint string) string { return "workspace-overlap-" + fingerprint + ".edge" }

func formatOverlap(o control.EdgeOverlap) string {
	return fmt.Sprintf("%d %d %d %d\n", o.Local.Start, o.Local.End, o.Remote.Start, o.Remote.End)
}

func readOverlap(directory *securefs.Directory, fingerprint string) (control.EdgeOverlap, error) {
	var o control.EdgeOverlap
	f, err := directory.Open(overlapFilename(fingerprint))
	if errors.Is(err, os.ErrNotExist) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	defer f.Close()
	if err := peercredentials.ValidateSecurityFileHandle(f); err != nil {
		return o, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, 13))
	if err != nil {
		return o, err
	}
	parts := strings.Fields(string(raw))
	if len(parts) != 4 {
		return o, control.ErrInvalidBoundaryConfig
	}
	for i, dst := range []*int32{&o.Local.Start, &o.Local.End, &o.Remote.Start, &o.Remote.End} {
		n, err := strconv.ParseInt(parts[i], 10, 32)
		if err != nil {
			return control.EdgeOverlap{}, control.ErrInvalidBoundaryConfig
		}
		*dst = int32(n)
	}
	if !o.Valid() || formatOverlap(o) != string(raw) {
		return control.EdgeOverlap{}, control.ErrInvalidBoundaryConfig
	}
	return o, nil
}

func (store *Store) SetWorkspaceOverlap(alias, fingerprint string, overlap control.EdgeOverlap) (ConnectionProfile, string, error) {
	if store == nil || validateFingerprint(fingerprint) != nil || !overlap.Valid() {
		return ConnectionProfile{}, "", control.ErrInvalidBoundaryConfig
	}
	document, directory, release, err := store.openLocked(false)
	if err != nil {
		return ConnectionProfile{}, "", err
	}
	defer release()
	peer, err := resolveConnectionPeer(document, alias)
	if err != nil {
		return ConnectionProfile{}, "", err
	}
	if peer.Fingerprint != fingerprint {
		return ConnectionProfile{}, "", ErrPeerNotFound
	}
	profile, err := readConnection(directory, fingerprint)
	if err != nil {
		return ConnectionProfile{}, "", err
	}
	edge, err := readVertical(directory, fingerprint)
	if err != nil {
		return ConnectionProfile{}, "", err
	}
	err = writeConnectionFile(directory, overlapFilename(fingerprint), []byte(formatOverlap(overlap)))
	return profile, edge, err
}
