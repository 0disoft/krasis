package appsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
)

const routeFile = "workspace-routes-v1.json"
const routeLimit = 24

type routeEntry struct {
	Key     string `json:"key"`
	Address string `json:"address"`
}

func routeKey(base, fp, site string) string {
	if !validGroupPeer(fp) || !validGroupPeer(site) {
		return ""
	}
	p, err := LoadWorkspaceProfiles(base)
	if err != nil {
		return ""
	}
	if _, member := p.Spaces[p.Active].Members[fp]; p.Active != WorkspaceAll && !member {
		return ""
	}
	sum := sha256.Sum256([]byte(string(p.Active) + "\x00" + fp + site))
	return hex.EncodeToString(sum[:])
}

func readRoutes(base string) ([]routeEntry, error) {
	var routes []routeEntry
	err := read(base, routeFile, &routes)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || len(routes) > routeLimit {
		return nil, errInvalidDocument
	}
	return routes, nil
}

// WorkspaceRoute returns an optional hint and a writer scoped to the same
// workspace. Neither operation changes the active workspace or its targets.
func WorkspaceRoute(base, fp, site string) (string, func(string)) {
	key := routeKey(base, fp, site)
	if key == "" {
		return "", nil
	}
	routes, err := readRoutes(base)
	if err != nil {
		return "", nil
	}
	var preferred string
	for _, r := range routes {
		if r.Key == key {
			preferred = r.Address
			break
		}
	}
	return preferred, func(address string) {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !ap.Addr().Is4() || !ap.Addr().IsPrivate() || ap.Port() == 0 {
			return
		}
		lock, err := LockPreferences(base)
		if err != nil {
			return
		}
		defer lock.Close()
		if key != routeKey(base, fp, site) {
			return
		}
		current, err := readRoutes(base)
		if err != nil {
			return
		}
		entry := routeEntry{key, address}
		if len(current) > 0 && current[0] == entry {
			return
		}
		next := []routeEntry{entry}
		for _, r := range current {
			if r.Key != key {
				next = append(next, r)
			}
			if len(next) == routeLimit {
				break
			}
		}
		_ = write(base, routeFile, next)
	}
}
