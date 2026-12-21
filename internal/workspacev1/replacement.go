package workspacev1

import "math"

// Replacement is expressed relative to the stable device, not the host
// reading the request. Replacing a role always starts with zero permissions.
// A later, independently approved revision may reissue individual grants.
type Replacement struct {
	Device, OldRole, NewRole, NewPin string
	Generation                       uint64
	LostKey, GrantOnly               bool
	Send, Receive                    Permissions
}

func (d Document) Role(id string) string {
	dev, ok := d.Devices[id]
	if !ok {
		return ""
	}
	if n := len(dev.ReplacementRoles); n != 0 {
		return dev.ReplacementRoles[n-1]
	}
	return id
}

func (d Document) Other() string {
	for id := range d.Devices {
		if id != d.Local {
			return id
		}
	}
	return ""
}

func (d Document) Permissions(source, target string) Permissions {
	g, _ := d.grant(source, target)
	return Permissions{Input: g.Input, Text: g.Text, Images: g.Images, Files: g.Files}
}

func (d Document) AllowsInput(source, target string, revision uint64) bool {
	g, ok := d.grant(source, target)
	return ok && g.Input && g.Revision == revision
}

func (d Document) ReplacePair(expected uint64, r Replacement) (Document, error) {
	if expected != d.Revision || expected == math.MaxUint64 {
		return Document{}, ErrStale
	}
	if _, err := d.PairDigest(); err != nil {
		return Document{}, err
	}
	device := d.Devices[r.Device]
	if !d.Live(r.Device) || device.Generation != r.Generation || d.Role(r.Device) != r.OldRole {
		return Document{}, ErrDenied
	}
	if r.GrantOnly {
		if r.Generation < 2 || r.LostKey || r.NewPin != "" || r.NewRole != "" {
			return Document{}, ErrInvalid
		}
		next := d.Clone()
		next.Revision++
		s := next.Spaces[next.Active]
		other := next.Other()
		if r.Device != next.Local {
			other = next.Local
		}
		s.Grants = []Grant{r.Send.grant(r.Device, other), r.Receive.grant(other, r.Device)}
		if r.Device > other {
			s.Grants[0], s.Grants[1] = s.Grants[1], s.Grants[0]
		}
		for i := range s.Grants {
			s.Grants[i].Revision = next.Revision
		}
		next.Spaces[next.Active] = s
		return next, next.Validate()
	}
	if !ValidHex(r.NewRole, 32) || r.Send != (Permissions{}) || r.Receive != (Permissions{}) {
		return Document{}, ErrDenied
	}
	next, err := d.Rotate(expected, r.Device, device.Key, r.NewPin, true)
	if err != nil {
		return Document{}, err
	}
	dev := next.Devices[r.Device]
	dev.ReplacementRoles = append(dev.ReplacementRoles, r.NewRole)
	next.Devices[r.Device] = dev
	if _, err = next.PairDigest(); err != nil {
		return Document{}, err
	}
	return next, nil
}
