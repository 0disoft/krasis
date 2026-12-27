package peerdiscovery

import (
	"context"
	"net"
	"slices"
	"strings"

	"github.com/0disoft/krasis/internal/lanbroadcast"
)

// ResolveLocal uses the OS resolver on a fully qualified .local name only.
// Restrict hints to the previous private LAN and preserve the configured port.
func ResolveLocal(ctx context.Context, name, address string) []string {
	label, ok := strings.CutSuffix(name, ".local")
	if !ok || len(label) == 0 || len(label) > 63 || strings.ContainsAny(label, ".:/\\") {
		return nil
	}
	_, nets, err := broadcastTargets(Port)
	if err != nil {
		return nil
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", name+".")
	if err != nil {
		return nil
	}
	return localCandidates(address, nets, ips)
}

func localCandidates(address string, nets []*net.IPNet, ips []net.IP) []string {
	host, port, err := net.SplitHostPort(address)
	prev := net.ParseIP(host)
	if err != nil || prev.To4() == nil || !prev.IsPrivate() {
		return nil
	}
	var found string
	for _, ip := range ips {
		if ip.To4() == nil || !ip.IsPrivate() || ip.Equal(prev) ||
			slices.ContainsFunc(nets, func(n *net.IPNet) bool { return ip.Equal(n.IP) }) {
			continue
		}
		for _, n := range nets {
			if !n.Contains(prev) || !n.Contains(ip) || ip.Equal(lanbroadcast.Directed(n)) || ip.Equal(n.IP.Mask(n.Mask)) {
				continue
			}
			next := net.JoinHostPort(ip.String(), port)
			if found != "" && next != found {
				return nil
			}
			found = next
			break
		}
	}
	if found != "" {
		return []string{found}
	}
	return nil
}
