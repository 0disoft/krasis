// Package lanbroadcast shares IPv4 broadcast mechanics across LAN discovery protocols.
package lanbroadcast

import "net"

// PrivateTarget returns the interface subnet and its directed broadcast address.
func PrivateTarget(address net.Addr) (*net.IPNet, net.IP) {
	network, ok := address.(*net.IPNet)
	if !ok || network == nil || network.IP.To4() == nil || !network.IP.IsPrivate() || len(network.Mask) != net.IPv4len {
		return nil, nil
	}
	return network, Directed(network)
}

// Directed requires an IPv4 address with a four-byte mask.
func Directed(n *net.IPNet) net.IP {
	ip, mask := n.IP.To4(), n.Mask
	return net.IPv4(ip[0]|^mask[0], ip[1]|^mask[1], ip[2]|^mask[2], ip[3]|^mask[3])
}
