// Package workspacev1 owns the isolated major-version workspace model.
// A migrated document is a proposal. Its contents never authorize OS input.
package workspacev1

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"

	"github.com/0disoft/krasis/internal/control"
)

const Schema = "krasis.workspace/v1"

var ErrInvalid = errors.New("invalid workspace")
var ErrStale = errors.New("workspace revision changed")
var ErrDenied = errors.New("workspace operation denied")

// SeedID is used only during the first import. Subsequent rotations retain the ID.
func SeedID(kind, source string) string {
	digest := sha256.Sum256([]byte("krasis.workspace/v1/" + kind + "/" + source))
	return hex.EncodeToString(digest[:16])
}
func ValidHex(s string, n int) bool {
	if n <= 0 || n%2 != 0 || len(s) != n {
		return false
	}
	for i := 0; i < n; i++ {
		ch := s[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

type Device struct {
	ReplacementRoles []string   `json:"replacementRoles,omitempty"`
	Name             string     `json:"name"`
	Key              string     `json:"key"`
	Previous         []string   `json:"previous,omitempty"`
	Generation       uint64     `json:"generation"`
	Revoked          bool       `json:"revoked,omitempty"`
	Group            string     `json:"group,omitempty"`
	Endpoints        []Endpoint `json:"endpoints,omitempty"`
}
type Endpoint struct {
	Address string `json:"address"`
	Kind    string `json:"kind"`
}
type Display struct {
	Device    string `json:"device"`
	Confirmed bool   `json:"confirmed"`
}
type Port struct {
	Display string             `json:"display"`
	Edge    control.ScreenEdge `json:"edge"`
	Span    control.EdgeSpan   `json:"span"`
}
type Route struct {
	From  Port  `json:"from"`
	To    Port  `json:"to"`
	Rearm int32 `json:"rearm"`
}
type Grant struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	Revision uint64 `json:"revision"`
	Input    bool   `json:"input,omitempty"`
	Text     bool   `json:"text,omitempty"`
	Images   bool   `json:"images,omitempty"`
	Files    bool   `json:"files,omitempty"`
}
type Space struct {
	Name    string            `json:"name"`
	Members map[string]string `json:"members"`
	Input   string            `json:"input,omitempty"`
	Files   string            `json:"files,omitempty"`
	Routes  map[string]Route  `json:"routes"`
	Grants  []Grant           `json:"grants,omitempty"`
}
type Document struct {
	Schema         string             `json:"schemaVersion"`
	Revision       uint64             `json:"revision"`
	SourceRevision uint64             `json:"sourceRevision"`
	Local          string             `json:"local"`
	Active         string             `json:"active"`
	Devices        map[string]Device  `json:"devices"`
	Displays       map[string]Display `json:"displays"`
	Spaces         map[string]Space   `json:"spaces"`
	Shortcuts      map[string]string  `json:"shortcuts,omitempty"`
}

func (d Document) Live(id string) bool { v, ok := d.Devices[id]; return ok && !v.Revoked }
func (d Document) Validate() error {
	if d.Schema != Schema || d.Revision == 0 || !d.Live(d.Local) || len(d.Devices) > 1024 || len(d.Displays) > 4096 || len(d.Spaces) > 64 {
		return ErrInvalid
	}
	if _, ok := d.Spaces[d.Active]; !ok {
		return ErrInvalid
	}
	keys := map[string]bool{}
	for id, v := range d.Devices {
		if !ValidHex(id, 32) || v.Generation == 0 || len(v.Endpoints) > 32 || len(v.Name) > 512 {
			return ErrInvalid
		}
		for _, k := range append([]string{v.Key}, v.Previous...) {
			if !ValidHex(k, 64) || keys[k] {
				return ErrInvalid
			}
			keys[k] = true
		}
		for _, ep := range v.Endpoints {
			addr, err := netip.ParseAddrPort(ep.Address)
			ip := addr.Addr().Unmap()
			if err != nil || addr.Port() == 0 || addr.Addr().Zone() != "" || (!ip.IsPrivate() && !ip.IsLoopback()) || (ep.Kind != "bind" && ep.Kind != "dial") {
				return ErrInvalid
			}
		}
	}
	for id, v := range d.Displays {
		if !ValidHex(id, 32) || !d.Live(v.Device) {
			return ErrInvalid
		}
	}
	for k, id := range d.Shortcuts {
		if len(k) != 1 || k < "1" || k > "9" || !d.Live(id) || id == d.Local {
			return ErrInvalid
		}
	}
	for id, s := range d.Spaces {
		if !ValidHex(id, 32) || len(s.Routes) > 1024 || len(s.Grants) > 4096 {
			return ErrInvalid
		}
		member := func(id string) bool { _, ok := s.Members[id]; return ok && d.Live(id) }
		if !member(d.Local) || s.Input != "" && !member(s.Input) || s.Files != "" && !member(s.Files) {
			return ErrInvalid
		}
		for dev := range s.Members {
			if !d.Live(dev) {
				return ErrInvalid
			}
		}
		grants := map[[2]string]bool{}
		for _, g := range s.Grants {
			pair := [2]string{g.Source, g.Target}
			if !member(g.Source) || !member(g.Target) || g.Source == g.Target || g.Revision == 0 || g.Revision > d.Revision || grants[pair] {
				return ErrInvalid
			}
			grants[pair] = true
		}
		type boundary struct {
			display string
			edge    control.ScreenEdge
		}
		occupied := map[boundary][]control.EdgeSpan{}
		for rid, r := range s.Routes {
			if !ValidHex(rid, 32) || r.From.Display == r.To.Display || r.From.Edge.Opposite() != r.To.Edge || (r.Rearm != 32 && r.Rearm != 64 && r.Rearm != 128) {
				return ErrInvalid
			}
			for _, p := range []Port{r.From, r.To} {
				if !member(d.Displays[p.Display].Device) || !p.Edge.Valid() || !p.Span.Valid() {
					return ErrInvalid
				}
			}
			b := boundary{r.From.Display, r.From.Edge}
			for _, span := range occupied[b] {
				// Endpoints are inclusive in control.EdgeSpan.
				if r.From.Span.Start <= span.End && span.Start <= r.From.Span.End {
					return ErrInvalid
				}
			}
			occupied[b] = append(occupied[b], r.From.Span)
		}
	}
	return nil
}

func (d Document) grant(source, target string) (Grant, bool) {
	if !d.Live(source) || !d.Live(target) {
		return Grant{}, false
	}
	for _, g := range d.Spaces[d.Active].Grants {
		if g.Source == source && g.Target == target {
			return g, true
		}
	}
	return Grant{}, false
}

// Resolve maps a physical crossing without granting authority. Unconfirmed
// synthetic displays from migration never take part in a live route.
func (d Document) Resolve(display string, edge control.ScreenEdge, h control.EdgeHeight) (string, control.EdgeHeight, bool) {
	for id, r := range d.Spaces[d.Active].Routes {
		if r.From.Display != display || r.From.Edge != edge || !d.Displays[display].Confirmed || !d.Displays[r.To.Display].Confirmed {
			continue
		}
		overlap := control.EdgeOverlap{Local: r.To.Span, Remote: r.From.Span}
		if mapped, ok := overlap.FromRemote(h); ok {
			return id, mapped, true
		}
	}
	return "", 0, false
}
