//go:build workspace_preview

package appsettings

import (
	"net/netip"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// A receipt, never a substitute for the reviewed endpoint or TLS identity.
type MotionAddressReceipt struct {
	Schema, PairDigest, Group, Command, Original, Address string
	Revision, Term                                        uint64
}

func (j *PairJournal) SaveMotionAddress(original, address string, port uint16, cmd v2.Command) error {
	s := j.State()
	ip, err := netip.ParseAddr(address)
	if err != nil || !s.InputV4() || s.Transition == nil || s.Transition.Command != cmd || s.Outstanding || !cmd.Valid() || s.Document.Revision != cmd.Revision || s.Floor != cmd.Expected+1 {
		return v1.ErrDenied
	}
	return write(j.base, "motion-address-v1.json", MotionAddressReceipt{
		Schema: "krasis.motion-address/v1", PairDigest: s.Digest, Group: cmd.Group, Command: cmd.ID, Original: original, Address: netip.AddrPortFrom(ip, port).String(), Revision: cmd.Revision, Term: s.Floor,
	})
}
