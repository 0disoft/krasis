package residentagent

import (
	"net"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/truststore"
)

// Called under Operations.mu. A delayed approval may never retarget a new peer.
func (o *Operations) confirmNetwork(r localapi.ConnectionRequest, result localapi.ConnectionResult) localapi.ConnectionResult {
	result.Code = "network_selection_unavailable"
	return o.confirmAdapter(r, result, net.Interfaces, (*net.Interface).Addrs)
}

func (o *Operations) confirmAdapter(r localapi.ConnectionRequest, result localapi.ConnectionResult, interfaces func() ([]net.Interface, error), addrs func(*net.Interface) ([]net.Addr, error)) localapi.ConnectionResult {
	store, ok := o.trust.(*truststore.Store)
	if !ok || o.sessionDone == nil || o.manualStop || o.stateLocked() != "RECONNECTING" || o.listenerStage != "address_listener_bind_failed" || r.PeerAlias != o.peerAlias || r.Fingerprint != o.sessionFingerprint {
		return result
	}
	p, err := store.Connection(r.PeerAlias)
	if err != nil || p.Fingerprint != r.Fingerprint {
		return result
	}
	nics, err := interfaces()
	if err != nil {
		return result
	}
	digest, valid := confirmedAdapter(p, nics, addrs)
	if !valid {
		return result
	}
	if _, err = store.ListenerHint(r.PeerAlias, p, &digest); err != nil {
		return result
	}
	if o.sessionOutcome != nil && o.sessionOutcome.retryNetwork != nil {
		o.sessionOutcome.retryNetwork()
	}
	result.Code, result.Status, result.Profile = "network_selected", "COMPLETED", &p
	return result
}
