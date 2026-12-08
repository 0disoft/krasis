package truststore

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

const ConnectionSchemaVersion = "krasis.connection-profile/v1"

var (
	ErrAliasAmbiguous          = errors.New("peer alias is ambiguous")
	ErrConnectionNotConfigured = errors.New("connection profile is not configured")
	ErrConnectionChanged       = errors.New("connection address changed")
)

// Address is the remote dial address when the peer is LISTENER, and the local
// bind address when the peer is CONNECTOR. Edge is the local exit edge.
type ConnectionSettings struct {
	Address       string `json:"address"`
	Edge          string `json:"edge"`
	RearmDistance int32  `json:"rearmDistance,omitempty"`
}

// Zero preserves the pre-setting product default for existing profiles.
func (settings ConnectionSettings) Rearm() int32 {
	if settings.RearmDistance == 0 {
		return 32
	}
	return settings.RearmDistance
}

func ValidRearm(distance int32) bool { return distance == 32 || distance == 64 || distance == 128 }

func ValidVerticalEdge(edge string) bool { return edge == "TOP" || edge == "BOTTOM" }

func ValidEdge(edge string) bool { return edge == "LEFT" || edge == "RIGHT" }

type ConnectionProfile struct {
	SchemaVersion string `json:"schemaVersion"`
	Fingerprint   string `json:"fingerprint"`
	ConnectionSettings
}

func (profile ConnectionProfile) Validate() error {
	if profile.SchemaVersion != ConnectionSchemaVersion {
		return errors.New("unsupported connection profile schema")
	}
	if err := validateFingerprint(profile.Fingerprint); err != nil {
		return err
	}
	return profile.ConnectionSettings.Validate()
}

func (settings ConnectionSettings) Validate() error {
	if !ValidRearm(settings.Rearm()) {
		return errors.New("invalid rearm distance")
	}
	address, err := netip.ParseAddrPort(settings.Address)
	if err != nil || address.Port() == 0 || address.Addr().Zone() != "" {
		return errors.New("connection requires an IP address and nonzero port")
	}
	ip := address.Addr().Unmap()
	if (!ip.IsPrivate() && !ip.IsLoopback()) || ip.IsUnspecified() || ip.IsMulticast() {
		return errors.New("connection address must be private or loopback")
	}
	if !ValidEdge(settings.Edge) {
		return errors.New("connection edge must be LEFT or RIGHT")
	}
	return nil
}

// SetConnection uses the trust-store lock so alias resolution and persistence
// cannot race with a trust change. It never grants trust or inbound permission.
func (store *Store) SetConnection(alias string, settings ConnectionSettings) (ConnectionProfile, error) {
	return store.setConnection(alias, "", settings, false, "", false)
}

// SetConnectionAddress preserves layout and rejects stale routing discoveries.
// The caller must authenticate a remote candidate before saving its address.
func (store *Store) SetConnectionAddress(alias, fingerprint, expectedAddress, address string) (ConnectionProfile, error) {
	if validateFingerprint(fingerprint) != nil || expectedAddress == "" || (ConnectionSettings{Address: address, Edge: "LEFT"}).Validate() != nil {
		return ConnectionProfile{}, errors.New("invalid address edit")
	}
	return store.setConnection(alias, fingerprint, ConnectionSettings{Address: address}, true, expectedAddress, false)
}

// SetConnectionEdge binds the edit to a device and preserves its address under
// the same store lock as alias resolution and publication.
func (store *Store) SetConnectionEdge(alias, fingerprint, edge string) (ConnectionProfile, error) {
	if validateFingerprint(fingerprint) != nil || !ValidEdge(edge) {
		return ConnectionProfile{}, errors.New("invalid edge selection")
	}
	return store.setConnection(alias, fingerprint, ConnectionSettings{Edge: edge}, true, "", false)
}

func (store *Store) SetConnectionRearm(alias, fingerprint string, distance int32) (ConnectionProfile, error) {
	if validateFingerprint(fingerprint) != nil || !ValidRearm(distance) {
		return ConnectionProfile{}, errors.New("invalid rearm selection")
	}
	return store.setConnection(alias, fingerprint, ConnectionSettings{RearmDistance: distance}, true, "", false)
}

func (store *Store) SetWorkspaceHorizontalEdge(alias, fingerprint, edge string) (ConnectionProfile, error) {
	if validateFingerprint(fingerprint) != nil || !ValidEdge(edge) {
		return ConnectionProfile{}, errors.New("invalid edge selection")
	}
	return store.setConnection(alias, fingerprint, ConnectionSettings{Edge: edge}, true, "", true)
}

func (store *Store) setConnection(alias, fingerprint string, settings ConnectionSettings, edgeOnly bool, expectedAddress string, clearVertical bool) (ConnectionProfile, error) {
	if store == nil {
		return ConnectionProfile{}, errors.New("trust store is not initialized")
	}
	if err := settings.Validate(); err != nil && !edgeOnly {
		return ConnectionProfile{}, err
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
	// Refuse to overwrite corrupt existing data as though it were absent.
	if edgeOnly && peer.Fingerprint != fingerprint {
		return ConnectionProfile{}, ErrPeerNotFound
	}
	previous, err := readConnection(directory, peer.Fingerprint)
	if err != nil && (edgeOnly || !errors.Is(err, ErrConnectionNotConfigured)) {
		return ConnectionProfile{}, err
	}
	if edgeOnly {
		if expectedAddress != "" {
			if previous.Address != expectedAddress {
				return ConnectionProfile{}, ErrConnectionChanged
			}
			settings.Edge, settings.RearmDistance = previous.Edge, previous.RearmDistance
		} else {
			settings.Address = previous.Address
			if settings.Edge == "" {
				settings.Edge = previous.Edge
			} else {
				settings.RearmDistance = previous.RearmDistance
			}
		}
	}
	profile := ConnectionProfile{SchemaVersion: ConnectionSchemaVersion, Fingerprint: peer.Fingerprint, ConnectionSettings: settings}
	data, err := json.Marshal(profile)
	if err != nil {
		return ConnectionProfile{}, err
	}
	if err := writeConnectionFile(directory, connectionFilename(peer.Fingerprint), data); err != nil {
		return ConnectionProfile{}, err
	}
	if clearVertical {
		err := directory.Remove(verticalFilename(peer.Fingerprint))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return ConnectionProfile{}, err
		}
	}
	return profile, nil
}

func writeConnectionFile(directory *securefs.Directory, destination string, data []byte) error {
	file, name, err := directory.CreateTemporary(".connection-", 0o600)
	if err != nil {
		return err
	}
	defer directory.Remove(name)
	defer file.Close()
	if err := peercredentials.ProtectSecurityFileHandle(file); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return directory.Replace(name, destination)
}

func (store *Store) Connection(alias string) (ConnectionProfile, error) {
	profile, _, err := store.ConnectionWithPeer(alias)
	return profile, err
}

// ConnectionWithPeer returns the profile and the peer already resolved under
// the same shared lock. It avoids a second full-store read just to recover the
// peer's role; subsequent certificate/permission checks must still use live trust.
func (store *Store) ConnectionWithPeer(alias string) (ConnectionProfile, PeerRecord, error) {
	profile, peer, _, _, err := store.workspaceConnection(alias, false, false)
	return profile, peer, err
}

func (store *Store) WorkspaceConnection(alias string) (ConnectionProfile, PeerRecord, string, error) {
	profile, peer, edge, _, err := store.workspaceConnection(alias, true, false)
	return profile, peer, edge, err
}

func (store *Store) WorkspaceConnectionOverlap(alias string, loadVertical bool) (ConnectionProfile, PeerRecord, string, control.EdgeOverlap, error) {
	return store.workspaceConnection(alias, loadVertical, true)
}

func (store *Store) workspaceConnection(alias string, loadVertical, withOverlap bool) (ConnectionProfile, PeerRecord, string, control.EdgeOverlap, error) {
	if store == nil {
		return ConnectionProfile{}, PeerRecord{}, "", control.EdgeOverlap{}, errors.New("trust store is not initialized")
	}
	document, directory, release, err := store.openReadLocked()
	if err != nil {
		return ConnectionProfile{}, PeerRecord{}, "", control.EdgeOverlap{}, err
	}
	defer release()
	peer, err := resolveConnectionPeer(document, alias)
	if err != nil {
		return ConnectionProfile{}, PeerRecord{}, "", control.EdgeOverlap{}, err
	}
	profile, err := readConnection(directory, peer.Fingerprint)
	if err != nil {
		return profile, peer, "", control.EdgeOverlap{}, err
	}
	var edge string
	if loadVertical {
		edge, err = readVertical(directory, peer.Fingerprint)
	}
	var overlap control.EdgeOverlap
	if err == nil && withOverlap {
		overlap, err = readOverlap(directory, peer.Fingerprint)
	}
	return profile, peer, edge, overlap, err
}

func resolveConnectionPeer(document Document, alias string) (PeerRecord, error) {
	if err := validateAlias(alias); err != nil {
		return PeerRecord{}, err
	}
	var matched *PeerRecord
	for _, peer := range document.Peers {
		if peer.Alias != alias || peer.RevokedAt != nil {
			continue
		}
		if matched != nil {
			return PeerRecord{}, ErrAliasAmbiguous
		}
		matched = &peer
	}
	if matched == nil {
		return PeerRecord{}, ErrPeerNotFound
	}
	return *matched, nil
}

func connectionFilename(fingerprint string) string { return "connection-" + fingerprint + ".json" }

func readConnection(directory *securefs.Directory, fingerprint string) (ConnectionProfile, error) {
	return readConnectionVerified(directory, fingerprint, peercredentials.ValidateSecurityFileHandle)
}

func readConnectionVerified(directory *securefs.Directory, fingerprint string, validate func(*os.File) error) (ConnectionProfile, error) {
	file, err := directory.Open(connectionFilename(fingerprint))
	if errors.Is(err, os.ErrNotExist) {
		return ConnectionProfile{}, ErrConnectionNotConfigured
	}
	if err != nil {
		return ConnectionProfile{}, err
	}
	defer file.Close()
	if err := validate(file); err != nil {
		return ConnectionProfile{}, err
	}
	const maxConnectionBytes = 4096
	data, err := io.ReadAll(io.LimitReader(file, maxConnectionBytes+1))
	if err != nil {
		return ConnectionProfile{}, err
	}
	if len(data) > maxConnectionBytes {
		return ConnectionProfile{}, errors.New("connection profile exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var profile ConnectionProfile
	if err := decoder.Decode(&profile); err != nil {
		return ConnectionProfile{}, err
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return ConnectionProfile{}, err
	}
	if profile.SchemaVersion != ConnectionSchemaVersion || profile.Fingerprint != fingerprint {
		return ConnectionProfile{}, errors.New("connection profile identity mismatch")
	}
	return profile, profile.Validate()
}
