package workspacev1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const MigrationSchema = "krasis.migration/v1"

type Request struct {
	Action    string `json:"action"`
	Expected  uint64 `json:"expectedRevision,omitempty"`
	Operation string `json:"operationId,omitempty"`
	Plan      string `json:"plan,omitempty"`
}

func (r Request) Valid() bool {
	switch r.Action {
	case "layout-preview":
		return r.Expected > 0 && r.Operation == "" && r.Plan == ""
	case "status":
		return r.Expected == 0 && r.Plan == "" && (r.Operation == "" || ValidHex(r.Operation, 32))
	case "check", "pair-status":
		return r.Expected == 0 && r.Operation == "" && r.Plan == ""
	case "stage":
		return ValidHex(r.Operation, 32) && ValidHex(r.Plan, 64)
	case "rollback":
		return ValidHex(r.Operation, 32) && r.Expected > 0 && r.Plan == ""
	}
	return false
}

// Comparison contains only aggregate, offline routing observations.
type Comparison struct {
	Routes     int `json:"routes"`
	Mismatches int `json:"mismatches"`
	Invalid    int `json:"invalid"`
}
type Report struct {
	LocalKeyGeneration  uint64 `json:"localKeyGeneration,omitempty"`
	RemoteKeyGeneration uint64 `json:"remoteKeyGeneration,omitempty"`
	ReplacementState    string `json:"replacementState,omitempty"`

	PreviewRevision      uint64      `json:"previewRevision,omitempty"`
	UnavailableDevices   int         `json:"unavailableDevices,omitempty"`
	UnconfirmedDisplays  int         `json:"unconfirmedDisplays,omitempty"`
	LayoutRevision       uint64      `json:"layoutRevision,omitempty"`
	OldestLayoutRevision uint64      `json:"oldestLayoutRevision,omitempty"`
	LayoutPending        bool        `json:"layoutPending,omitempty"`
	Comparison           *Comparison `json:"comparison,omitempty"`
	Schema               string      `json:"schemaVersion"`
	Code                 string      `json:"code"`
	Revision             uint64      `json:"revision"`
	Plan                 string      `json:"plan,omitempty"`
	Operation            string      `json:"operationId,omitempty"`
	Devices              int         `json:"devices"`
	Spaces               int         `json:"spaces"`
	Routes               int         `json:"proposedRoutes"`
	Conflicts            int         `json:"conflicts"`
	Missing              int         `json:"missingReferences"`
	Revoked              int         `json:"revoked"`
	Review               int         `json:"reviewPermissions"`
	Outdated             bool        `json:"outdated,omitempty"`
	Staged               bool        `json:"staged"`
}
type Proposal struct {
	Workspace Document `json:"workspace"`
	// All legacy placement hints are retained, including ambiguous ones.
	Hints     map[string]Route `json:"hints"`
	Review    map[string]bool  `json:"review"`
	Missing   int              `json:"missing"`
	Conflicts int              `json:"conflicts"`
}

func (p Proposal) Digest() string {
	raw, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (p Proposal) Report() Report {
	d := p.Workspace
	r := Report{Schema: MigrationSchema, Code: "checked", Plan: p.Digest(), Spaces: len(d.Spaces), Routes: len(p.Hints), Review: len(p.Review), Missing: p.Missing, Conflicts: p.Conflicts}
	for id, v := range d.Devices {
		if v.Revoked {
			r.Revoked++
		} else if id != d.Local {
			r.Devices++
		}
	}
	return r
}
