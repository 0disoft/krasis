package appsettings

import (
	"encoding/json"
	"errors"
	"github.com/0disoft/krasis/internal/workspacev1"
	"os"
)

const previewName = "workspace-v1-staged.json"
const previewLimit = 2 << 20

type Stage struct {
	Revision uint64                `json:"revision"`
	Request  workspacev1.Request   `json:"request"`
	Proposal *workspacev1.Proposal `json:"proposal,omitempty"`
}

func ReadStage(base string) (Stage, error) {
	var s Stage
	err := read(base, previewName, &s)
	if errors.Is(err, os.ErrNotExist) {
		return Stage{}, nil
	}
	if err != nil {
		return Stage{}, err
	}
	if s.Revision == 0 || s.Request.Expected != s.Revision-1 || !s.Request.Valid() {
		return Stage{}, errInvalidDocument
	}
	if s.Proposal == nil {
		if s.Request.Action != "rollback" {
			return Stage{}, errInvalidDocument
		}
	} else if s.Request.Action != "stage" || s.Request.Plan != s.Proposal.Digest() || s.Proposal.Workspace.Validate() != nil {
		return Stage{}, errInvalidDocument
	}
	return s, nil
}

// CommitStage never edits active settings. One protected atomic replacement
// contains both the proposal and its receipt, including a rollback tombstone.
func CommitStage(base string, req workspacev1.Request, p *workspacev1.Proposal) (Stage, error) {
	if !req.Valid() || req.Action != "stage" && req.Action != "rollback" {
		return Stage{}, workspacev1.ErrInvalid
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return Stage{}, err
	}
	defer lock.Close()
	old, err := ReadStage(base)
	if err != nil {
		return Stage{}, err
	}
	if old.Request == req {
		return old, nil
	}
	if old.Revision != req.Expected || old.Request.Operation == req.Operation || old.Revision == ^uint64(0) {
		return Stage{}, workspacev1.ErrStale
	}
	if req.Action == "stage" {
		if p == nil || p.Workspace.Validate() != nil || req.Plan != p.Digest() || p.Missing != 0 || p.Conflicts != 0 {
			return Stage{}, workspacev1.ErrStale
		}
	} else if p != nil || old.Proposal == nil {
		return Stage{}, workspacev1.ErrInvalid
	}
	next := Stage{Revision: old.Revision + 1, Request: req, Proposal: p}
	raw, err := json.Marshal(next)
	if err != nil || len(raw) > previewLimit {
		return Stage{}, workspacev1.ErrInvalid
	}
	return next, write(base, previewName, next)
}
