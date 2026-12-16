package residentagent

import (
	"crypto/sha256"
	"net"

	"github.com/0disoft/krasis/internal/truststore"
)

func adapterDigest(p truststore.ConnectionProfile, nic net.Interface, n *net.IPNet) ([32]byte, bool) {
	host, _, err := net.SplitHostPort(p.Address)
	old := net.ParseIP(host)
	ones, bits := n.Mask.Size()
	if err != nil || old.To4() == nil || !old.IsPrivate() || n.IP.To4() == nil || !n.IP.IsPrivate() ||
		bits != 32 || ones == 0 || !n.Contains(old) || nic.Flags&net.FlagUp == 0 || nic.Name == "" || len(nic.HardwareAddr) == 0 {
		return [32]byte{}, false
	}
	network := (&net.IPNet{IP: n.IP.Mask(n.Mask), Mask: n.Mask}).String()
	return sha256.Sum256([]byte(p.Fingerprint + "\x00" + p.Address + "\x00" + nic.Name + "\x00" + nic.HardwareAddr.String() + "\x00" + network)), true
}

func (s *productListen) rememberAdapter(p truststore.ConnectionProfile, index int) {
	if s.hint == nil || index == 0 {
		return
	}
	nic, err := net.InterfaceByIndex(index)
	if err != nil {
		return
	}
	addrs, err := nic.Addrs()
	if err != nil {
		return
	}
	host, _, _ := net.SplitHostPort(p.Address)
	for _, addr := range addrs {
		if n, ok := addr.(*net.IPNet); ok && n.IP.Equal(net.ParseIP(host)) {
			if digest, ok := adapterDigest(p, *nic, n); ok {
				if _, err := s.hint(p, &digest); err != nil {
					s.event("address_save_failed")
				}
			}
			return
		}
	}
}

func (s *productListen) restoredAdapter(p truststore.ConnectionProfile) int {
	if s.hint == nil {
		return 0
	}
	digest, err := s.hint(p, nil)
	if err != nil {
		return 0
	}
	nics, err := net.Interfaces()
	if err != nil {
		return 0
	}
	return matchAdapter(p, digest, nics, (*net.Interface).Addrs)
}

func matchAdapter(p truststore.ConnectionProfile, digest [32]byte, nics []net.Interface, addresses func(*net.Interface) ([]net.Addr, error)) int {
	for _, nic := range nics {
		addrs, err := addresses(&nic)
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if n, ok := addr.(*net.IPNet); ok {
				if got, valid := adapterDigest(p, nic, n); valid && got == digest {
					return nic.Index
				}
			}
		}
	}
	return 0
}

// Cache the selected interface even if the agent exits before its first bind.
// ListenerHint verifies the peer role, fingerprint and saved address under lock.
func seedListenerHint(store *truststore.Store, alias string, p truststore.ConnectionProfile) {
	listener := productListen{hint: func(p truststore.ConnectionProfile, digest *[32]byte) ([32]byte, error) {
		return store.ListenerHint(alias, p, digest)
	}}
	listener.rememberAdapter(p, interfaceForAddress(p.Address))
}

// A missing hint cannot authorize a move. After explicit local confirmation,
// accept only one up, non-loopback private interface on the saved subnet.
// Do not replace the address here: listenerForAttempt must bind successfully first.
func confirmedAdapter(p truststore.ConnectionProfile, nics []net.Interface, addresses func(*net.Interface) ([]net.Addr, error)) ([32]byte, bool) {
	var chosen [32]byte
	found := false
	for _, nic := range nics {
		if nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := addresses(&nic)
		if err != nil {
			return [32]byte{}, false
		}
		for _, a := range addrs {
			network, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			digest, ok := adapterDigest(p, nic, network)
			if !ok {
				continue
			}
			candidate, err := chooseInterfaceAddress(p.Address, addrs)
			if err != nil || candidate == p.Address || found {
				return [32]byte{}, false
			}
			chosen, found = digest, true
		}
	}
	return chosen, found
}
