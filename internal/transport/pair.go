package transport

import (
	"bytes"
	"encoding/json"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// PairDecision is only exchanged inside a fresh, pinned workspace channel.
// A match on the operation alone never constitutes agreement.
type PairDecision struct {
	Version   int    `json:"version"`
	Phase     string `json:"phase"`
	Operation string `json:"operation"`
	Digest    string `json:"digest"`
	Source    string `json:"source"`
	Floor     uint64 `json:"floor"`
}

func (m PairDecision) valid() bool {
	if m.Version != 1 || !v1.ValidHex(m.Operation, 32) || !v1.ValidHex(m.Digest, 64) || m.Floor == 0 || m.Floor >= ^uint64(0)-1 {
		return false
	}
	switch m.Phase {
	case "replacement-layout-review", "replacement-layout-prepared", "replacement-layout-committed", "withdraw", "layout-review", "layout-prepared", "layout-committed":
		return m.Source == ""
	case "review-file-v1", "file-progress", "handoff-prepared", "handoff", "handoff-committed", "split-review", "split-prepare", "split-committed", "review", "review-object", "prepare", "committed", "object", "stored":
		return v1.ValidHex(m.Source, 32)
	}
	return false
}

// ExchangePair writes in opposite orders so neither endpoint needs buffered writes.
func (c WorkspaceChannel) ExchangePair(local PairDecision, first bool) (uint64, error) {
	if c.Reader == nil || c.Writer == nil || c.Reader.version != 2 || c.Writer.version != 2 || c.Peer.Validate() != nil {
		return 0, ErrPeerAuthentication
	}
	if !local.valid() {
		return 0, ErrInvalidFrame
	}
	send := func() error {
		data, err := json.Marshal(local)
		if err != nil {
			return err
		}
		return c.Writer.WriteFrame(Frame{Kind: MessageControl, Payload: data})
	}
	if first {
		if err := send(); err != nil {
			return 0, err
		}
	}
	f, err := c.Reader.ReadFrame()
	if err != nil {
		return 0, err
	}
	var remote PairDecision
	if f.Kind != MessageControl || len(f.Payload) > 512 || json.Unmarshal(f.Payload, &remote) != nil || !remote.valid() {
		return 0, ErrInvalidFrame
	}
	want := local
	if local.Phase == "handoff" || local.Phase == "prepare" || local.Phase == "split-review" || local.Phase == "split-prepare" {
		want.Floor = remote.Floor
	}
	canonical, err := json.Marshal(want)
	if err != nil || !bytes.Equal(canonical, f.Payload) {
		return 0, ErrInvalidFrame
	}
	if !first {
		if err = send(); err != nil {
			return 0, err
		}
	}
	return max(local.Floor, remote.Floor), nil
}
