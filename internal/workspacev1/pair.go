package workspacev1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// PairReview records two explicit local decisions. Neither legacy inbound
// control nor membership in ALL implies a grant.
type PairReview struct {
	Plan                        string
	Peer                        string // locally pinned role certificate
	LocalDisplay, RemoteDisplay string
	Send, Receive               Permissions
}

type Permissions struct{ Input, Text, Images, Files bool }

func (p Permissions) grant(from, to string) Grant {
	return Grant{Source: from, Target: to, Revision: 1, Input: p.Input, Text: p.Text, Images: p.Images, Files: p.Files}
}

// PairDocument retains the local certificate pins for the receiver. The
// shared device IDs derive from role public keys, stable across leaf renewal.
func (p Proposal) PairDocument(r PairReview, localPin, localKey, remoteKey string) (Document, error) {
	if p.Missing != 0 || p.Conflicts != 0 || p.Workspace.Validate() != nil || p.Digest() != r.Plan ||
		!ValidHex(localKey, 64) || !ValidHex(remoteKey, 64) || localKey == remoteKey ||
		!ValidHex(r.LocalDisplay, 32) || !ValidHex(r.RemoteDisplay, 32) || r.LocalDisplay == r.RemoteDisplay {
		return Document{}, ErrInvalid
	}
	id := SeedID("device", r.Peer)
	route, ok := p.Hints[id]
	if !ok || !p.Workspace.Live(id) || p.Workspace.Devices[id].Key != r.Peer ||
		p.Workspace.Displays[route.From.Display].Device != p.Workspace.Local || p.Workspace.Displays[route.To.Display].Device != id {
		return Document{}, ErrDenied
	}
	self, other := SeedID("role", localKey), SeedID("role", remoteKey)
	first, last := min(self, other), max(self, other)
	space := SeedID("pair", first+last)
	route.From.Display, route.To.Display = r.LocalDisplay, r.RemoteDisplay
	forward, reverse := r.Send.grant(self, other), r.Receive.grant(other, self)
	if self != first {
		forward, reverse = reverse, forward
	}
	s := Space{Members: map[string]string{self: "", other: ""}, Routes: map[string]Route{
		SeedID("route", space+self): route, SeedID("route", space+other): {From: route.To, To: route.From, Rearm: route.Rearm},
	}, Grants: []Grant{forward, reverse}}
	d := Document{Schema: Schema, Revision: 1, SourceRevision: p.Workspace.SourceRevision, Local: self, Active: space,
		Devices:  map[string]Device{self: {Generation: 1, Key: localPin}, other: {Generation: 1, Key: r.Peer}},
		Displays: map[string]Display{r.LocalDisplay: {Device: self, Confirmed: true}, r.RemoteDisplay: {Device: other, Confirmed: true}},
		Spaces:   map[string]Space{space: s}}
	return d, d.Validate()
}

// PairDigest covers only shared authority. Local pins are checked separately
// against the TLS channel and the IDs were derived from both public keys.
func (d Document) PairDigest() (string, error) {
	if d.Validate() != nil || len(d.Devices) != 2 || len(d.Spaces) != 1 || len(d.Displays) != 2 {
		return "", ErrInvalid
	}
	s := d.Spaces[d.Active]
	if len(s.Members) != 2 || (len(s.Grants) != 2 && len(s.Grants) != 0) || len(s.Routes) != 2 {
		return "", ErrInvalid
	}
	members := make([]string, 0, 2)
	roles := map[string][]string{}
	used := map[string]bool{}
	for id := range s.Members {
		dev := d.Devices[id]
		if !d.Live(id) || dev.Generation-1 != uint64(len(dev.ReplacementRoles)) || len(dev.Previous) != len(dev.ReplacementRoles) {
			return "", ErrDenied
		}
		for _, key := range append([]string{id}, dev.ReplacementRoles...) {
			if !ValidHex(key, 32) || used[key] {
				return "", ErrDenied
			}
			used[key] = true
		}
		if len(dev.ReplacementRoles) > 0 {
			roles[id] = dev.ReplacementRoles
		}
		members = append(members, id)
	}
	if len(roles) == 0 && len(s.Grants) != 2 {
		return "", ErrDenied
	}
	slices.Sort(members)
	data, err := json.Marshal(struct {
		Schema, Space string
		Revision      uint64
		Members       []string
		Displays      map[string]Display
		Routes        map[string]Route
		Grants        []Grant
		Roles         map[string][]string `json:"roles,omitempty"`
	}{Schema, d.Active, d.Revision, members, d.Displays, s.Routes, s.Grants, roles})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
