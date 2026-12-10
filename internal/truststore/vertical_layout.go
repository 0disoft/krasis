package truststore

import (
	"errors"
	"io"
	"os"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

// An app selection never activates an abandoned g593 preview on upgrade.
// Older agents ignore this file and keep their existing horizontal profile.
func verticalFilename(fingerprint string) string {
	return "workspace-vertical-" + fingerprint + ".edge"
}

func readVertical(directory *securefs.Directory, fingerprint string) (string, error) {
	file, err := directory.Open(verticalFilename(fingerprint))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(file, 8))
	if err != nil {
		return "", err
	}
	switch string(data) {
	case "TOP\n":
		return "TOP", nil
	case "BOTTOM\n":
		return "BOTTOM", nil
	}
	return "", errors.New("invalid vertical layout")
}

// WorkspaceLayoutHints reports preferences for this authenticated peer only.
// A single read guard keeps the arrangement and segment snapshot consistent.
func (store *Store) WorkspaceLayoutHints(fingerprint string) (placement, profile string) {
	placement, profile, _ = store.WorkspaceBoundaryHints(fingerprint)
	return placement, profile
}

// WorkspaceBoundaryHints includes the exact edge for full-width layouts.
func (store *Store) WorkspaceBoundaryHints(fingerprint string) (placement, profile string, inputEdge control.ScreenEdge) {
	if store == nil || validateFingerprint(fingerprint) != nil {
		return "", "", ""
	}
	document, directory, release, err := store.openReadLocked()
	if err != nil {
		return "", "", ""
	}
	defer release()
	for _, peer := range document.Peers {
		if peer.Fingerprint != fingerprint || peer.RevokedAt != nil {
			continue
		}
		edge, err := readVertical(directory, fingerprint)
		if err != nil {
			return "", "", ""
		}
		placement = edge
		if edge == "" {
			placement = "HORIZONTAL"
		}
		overlap, err := readOverlap(directory, fingerprint)
		if err != nil {
			return placement, "", ""
		}
		if edge == "" {
			connection, err := readConnection(directory, fingerprint)
			if err != nil {
				return placement, "", ""
			}
			edge = connection.Edge
		}
		return placement, overlap.Profile(control.ScreenEdge(edge)), control.ScreenEdge(edge)
	}
	return "", "", ""
}

func (store *Store) WorkspacePlacement(fingerprint string) string {
	placement, _ := store.WorkspaceLayoutHints(fingerprint)
	return placement
}

func (store *Store) SetWorkspaceVerticalEdge(alias, fingerprint, edge string) (ConnectionProfile, error) {
	if store == nil || validateFingerprint(fingerprint) != nil || !ValidVerticalEdge(edge) {
		return ConnectionProfile{}, errors.New("invalid vertical layout selection")
	}
	document, directory, release, err := store.openLocked(false)
	if err != nil {
		return ConnectionProfile{}, err
	}
	defer release()
	peer, err := resolveConnectionPeer(document, alias)
	if err != nil {
		return ConnectionProfile{}, err
	}
	if peer.Fingerprint != fingerprint {
		return ConnectionProfile{}, ErrPeerNotFound
	}
	profile, err := readConnection(directory, fingerprint)
	if err != nil {
		return ConnectionProfile{}, err
	}
	if err := writeConnectionFile(directory, verticalFilename(fingerprint), []byte(edge+"\n")); err != nil {
		return ConnectionProfile{}, err
	}
	return profile, nil
}
