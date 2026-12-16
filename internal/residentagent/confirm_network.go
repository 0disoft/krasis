package residentagent

import (
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/truststore"
	"net"
)

// Called under Operations.mu. A delayed approval may never retarget a new peer.
func (o *Operations) confirmNetwork(r localapi.ConnectionRequest, result localapi.ConnectionResult) localapi.ConnectionResult {
	result.Code = "network_selection_unavailable"
	store, ok := o.trust.(*truststore.Store)
	if !ok || o.sessionDone == nil || o.manualStop || o.stateLocked() != "RECONNECTING" || o.listenerStage != "address_listener_bind_failed" || r.PeerAlias != o.peerAlias || r.Fingerprint != o.sessionFingerprint {
		return result
	}
	p, err := store.Connection(r.PeerAlias)
	if err != nil || p.Fingerprint != r.Fingerprint {
		return result
	}
	nics, err := net.Interfaces()
	if err != nil {
		return result
	}
	digest, valid := confirmedAdapter(p, nics, (*net.Interface).Addrs)
	if !valid {
		return result
	}
	if _, err = store.ListenerHint(r.PeerAlias, p, &digest); err != nil {
		return result
	}
	result.Code, result.Status, result.Profile = "network_selected", "COMPLETED", &p
	return result
}
