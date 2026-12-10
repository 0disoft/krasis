package peerdiscovery

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const ManagementPort = 45875
const managementPrefix = "krasis-management-discover-v1:"

func DiscoverManagement(ctx context.Context, port string) ([]string, error) {
	targets, networks, err := broadcastTargets(ManagementPort)
	if err != nil {
		return nil, err
	}
	return discoverWithPrefix(ctx, targets, managementPrefix+port+":", networks)
}

// Directed broadcasts reach the wildcard socket. Replies are sent from the
// actual management listener IP, only to senders on that interface's subnet.
func AdvertiseManagement(endpoints func() []string) (io.Closer, error) {
	ad, err := advertiseManagementAt(&net.UDPAddr{Port: ManagementPort}, endpoints)
	if err != nil {
		return nil, err
	}
	return ad, nil
}

func advertiseManagementAt(bind *net.UDPAddr, endpoints func() []string) (*advertisement, error) {
	conn, err := net.ListenUDP("udp4", bind)
	if err != nil {
		return nil, err
	}
	ad := &advertisement{conn: conn, done: make(chan struct{})}
	go func() {
		defer close(ad.done)
		defer conn.Close()
		var buffer [256]byte
		var last time.Time
		for {
			n, sender, err := conn.ReadFromUDP(buffer[:])
			if err != nil {
				return
			}
			request, tagged := strings.CutPrefix(string(buffer[:n]), managementPrefix)
			wantedPort, nonce, delimited := strings.Cut(request, ":")
			if !tagged || !delimited || !validNonce(nonce) || !localDiscoveryIP(sender.IP) || time.Since(last) < 50*time.Millisecond {
				continue
			}
			last = time.Now()
			networks, err := net.InterfaceAddrs()
			if err != nil {
				continue
			}
			for _, endpoint := range endpoints() {
				ip, port := managementReplyEndpoint(endpoint, wantedPort, sender.IP, networks)
				if ip == nil {
					continue
				}
				reply, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
				if err != nil {
					continue
				}
				_ = reply.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
				data, _ := json.Marshal(announcement{Nonce: nonce, Port: port})
				_, _ = reply.WriteToUDP(data, sender)
				_ = reply.Close()
			}
		}
	}()
	return ad, nil
}

func localDiscoveryIP(ip net.IP) bool {
	return ip.To4() != nil && (ip.IsPrivate() || ip.IsLoopback())
}

func managementReplyEndpoint(endpoint, wantedPort string, sender net.IP, networks []net.Addr) (net.IP, int) {
	host, rawPort, err := net.SplitHostPort(endpoint)
	ip := net.ParseIP(host)
	port, portErr := strconv.Atoi(rawPort)
	if err != nil || rawPort != wantedPort || portErr != nil || port < 1 || port >= 65535 || !localDiscoveryIP(ip) || !localDiscoveryIP(sender) {
		return nil, 0
	}
	for _, address := range networks {
		if network, ok := address.(*net.IPNet); ok && network.IP.Equal(ip) && network.Contains(sender) {
			return ip, port
		}
	}
	return nil, 0
}
