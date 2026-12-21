package residentagent

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// ReplacementApproval is local only. The two hosts independently review
// the same transition. No private material enters a journal or peer frame.
type ReplacementApproval struct {
	Confirmed string
	OldPublic ed25519.PublicKey
	Signature []byte
}

type ReplacementPreview struct {
	Device, OldRole, NewRole      string
	FromGeneration, ToGeneration  uint64
	LostKey, GrantOnly            bool
	PreviousSend, PreviousReceive v1.Permissions
	Send, Receive                 v1.Permissions
	Digest                        string
}

func PreviewReplacement(s appsettings.PairState, c appsettings.LayoutChange) (ReplacementPreview, error) {
	r := c.Replacement
	if r == (v1.Replacement{}) {
		return ReplacementPreview{}, v1.ErrInvalid
	}
	decision, err := s.PreviewLayout(c)
	if err != nil {
		return ReplacementPreview{}, err
	}
	next := r.Generation
	role := r.OldRole
	if !r.GrantOnly {
		next++
		role = r.NewRole
	}
	other := s.Document.Local
	if r.Device == other {
		other = s.Document.Other()
	}
	return ReplacementPreview{
		PreviousSend: s.Document.Permissions(r.Device, other), PreviousReceive: s.Document.Permissions(other, r.Device),
		Device: r.Device, OldRole: r.OldRole, NewRole: role, FromGeneration: r.Generation, ToGeneration: next,
		LostKey: r.LostKey, GrantOnly: r.GrantOnly, Send: r.Send, Receive: r.Receive, Digest: decision.Digest(),
	}, nil
}

func (p ReplacementPreview) SigningMessage() []byte {
	return []byte("krasis.workspace/replacement/v1/" + p.Digest)
}

func (p ReplacementPreview) verify(a ReplacementApproval) error {
	if a.Confirmed != p.Digest {
		return v1.ErrDenied
	}
	if p.LostKey || p.GrantOnly {
		if len(a.Signature) != 0 || len(a.OldPublic) != 0 {
			return v1.ErrDenied
		}
		return nil
	}
	if len(a.OldPublic) != ed25519.PublicKeySize {
		return v1.ErrDenied
	}
	der, err := x509.MarshalPKIXPublicKey(a.OldPublic)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(der)
	if v1.SeedID("role", hex.EncodeToString(hash[:])) != p.OldRole || !ed25519.Verify(a.OldPublic, p.SigningMessage(), a.Signature) {
		return v1.ErrDenied
	}
	return nil
}

// SignReplacement runs locally on the outgoing device before re-pairing.
// The proof carries no local confirmation for the two replacement endpoints.
func (o *Operations) SignReplacement(c appsettings.LayoutChange, role transport.AuthenticatedPeerRole, confirmed string) (ReplacementApproval, error) {
	s, err := appsettings.ReadPairState(o.localAppData)
	if err != nil {
		return ReplacementApproval{}, err
	}
	p, err := PreviewReplacement(s, c)
	if err != nil {
		return ReplacementApproval{}, err
	}
	if o.credentials == nil || p.Device != s.Document.Local || p.Digest != confirmed || p.LostKey || p.GrantOnly ||
		s.Last != nil && s.Last.Change == c {
		return ReplacementApproval{}, v1.ErrDenied
	}
	cert, err := o.credentials.OpenTransport(role, time.Now())
	if err != nil {
		return ReplacementApproval{}, err
	}
	private, ok := cert.PrivateKey.(ed25519.PrivateKey)
	if !ok || len(private) != ed25519.PrivateKeySize {
		return ReplacementApproval{}, v1.ErrDenied
	}
	proof := ReplacementApproval{Confirmed: confirmed, OldPublic: private.Public().(ed25519.PublicKey), Signature: ed25519.Sign(private, p.SigningMessage())}
	if err = p.verify(proof); err != nil {
		return ReplacementApproval{}, err
	}
	proof.Confirmed = ""
	return proof, nil
}

// Both sides retain their own protected journal. The replacement must
// already have completed the ordinary pairing and trust-store review.
func reviewedPair(s appsettings.PairState, r PairRun, localKey, remoteKey, localPin string, peers []truststore.MigrationPeer) (v1.Document, error) {
	if !s.Committed || s.Retired && !r.Withdraw || s.Operation != r.Operation || s.Stage != r.Stage || s.Pending != nil && r.Layout == nil {
		return v1.Document{}, v1.ErrDenied
	}
	d := s.Document
	id, other := d.Local, d.Other()
	if r.Layout != nil && r.Layout.Replacement != (v1.Replacement{}) {
		c := *r.Layout
		p, err := PreviewReplacement(s, c)
		if err != nil {
			return v1.Document{}, err
		}
		if err = p.verify(r.Approval); err != nil {
			return v1.Document{}, err
		}
		if s.Last == nil || s.Last.Change != c {
			if !p.GrantOnly && p.Device == other {
				revoked := false
				for _, entry := range peers {
					if entry.Fingerprint == d.Devices[other].Key && entry.RevokedAt != nil {
						revoked = true
					}
				}
				if !revoked {
					return v1.Document{}, v1.ErrDenied
				}
			}
			d, err = d.ReplacePair(c.Expected, c.Replacement)
			if err != nil {
				return v1.Document{}, err
			}
		}
	} else if s.CurrentPlan() != r.Review.Plan {
		return v1.Document{}, v1.ErrStale
	}
	if d.Role(id) != v1.SeedID("role", localKey) || d.Role(other) != v1.SeedID("role", remoteKey) ||
		d.Devices[other].Key != r.Review.Peer ||
		d.Displays[r.Review.LocalDisplay].Device != id || d.Displays[r.Review.RemoteDisplay].Device != other ||
		d.Permissions(id, other) != r.Review.Send || d.Permissions(other, id) != r.Review.Receive {
		return v1.Document{}, v1.ErrDenied
	}
	if r.Layout != nil && r.Layout.Replacement.Device == id && !r.Layout.Replacement.GrantOnly && localPin != r.Layout.Replacement.NewPin {
		return v1.Document{}, v1.ErrDenied
	}
	return d, nil
}

// The caller requests this only for a new profile. Once both prepares
// are durable, ordinary replacement retries use the local receipts.
func exchangeReplacementSeed(ch transport.WorkspaceChannel, j *appsettings.PairJournal, s appsettings.PairState, r PairRun, fresh bool) error {
	if !fresh {
		seed, err := s.ReplacementSeed(*r.Layout)
		if err != nil {
			return err
		}
		data, err := json.Marshal(seed)
		if err != nil {
			return err
		}
		return ch.Writer.WriteFrame(transport.Frame{Kind: transport.MessageControl, Payload: data})
	}
	frame, err := ch.Reader.ReadFrame()
	if err != nil {
		return err
	}
	var seed appsettings.PairSeed
	if frame.Kind != transport.MessageControl || json.Unmarshal(frame.Payload, &seed) != nil {
		return v1.ErrInvalid
	}
	canonical, err := json.Marshal(seed)
	if err != nil || !bytes.Equal(canonical, frame.Payload) {
		return v1.ErrInvalid
	}
	return j.SeedReplacement(seed, *r.Layout, r.Stage, r.Operation, r.Review.Plan, r.Review.Peer)
}
