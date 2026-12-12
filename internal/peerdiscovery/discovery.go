// Package peerdiscovery finds LAN routing hints. It grants no identity or permissions.
package peerdiscovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const Port = 45874
const prefix = "krasis-peer-discover-v1:"
const probeInterval = 250 * time.Millisecond

type announcement struct {
	Nonce string `json:"nonce"`
	Port  int    `json:"port"`
}

func validNonce(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16 && strings.ToLower(value) == value
}

type advertisement struct {
	conn *net.UDPConn
	done chan struct{}
	once sync.Once
}

func (a *advertisement) Close() error {
	var err error
	a.once.Do(func() { err = a.conn.Close() })
	<-a.done
	if errors.Is(err, net.ErrClosed) {
		err = nil
	}
	return err
}

// Advertise serves the selected interface and its directed broadcast. It discloses
// a port, not a fingerprint, alias, certificate, machine name or pairing secret.
func Advertise(ctx context.Context, inputAddress string) (io.Closer, error) {
	host, port, err := net.SplitHostPort(inputAddress)
	if err != nil {
		return nil, err
	}
	inputPort, err := strconv.Atoi(port)
	ip := net.ParseIP(host)
	if err != nil || inputPort < 1 || inputPort >= 65535 || ip.To4() == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
		return nil, errors.New("invalid discovery listener")
	}
	ad, err := advertiseAt(ctx, inputPort, &net.UDPAddr{IP: ip, Port: Port})
	if err != nil {
		// A nil *advertisement would still be a non-nil io.Closer.
		return nil, err
	}
	// Linux delivers directed broadcasts to the subnet broadcast address,
	// not to a socket bound to a host address. Keep unicast and reply from
	// the selected IP, without binding any wildcard listener.
	if runtime.GOOS == "linux" && ip.IsPrivate() {
		networks, _ := net.InterfaceAddrs()
		for _, item := range networks {
			n, ok := item.(*net.IPNet)
			if ok && n.IP.Equal(ip) {
				if extra, err := advertiseBroadcast(ctx, inputPort, ad.conn, n); err == nil {
					return advertisementPair{ad, extra}, nil
				}
				break
			}
		}
		// Keep direct discovery working even if another process owns the broadcast port.
		return unicastOnly{ad}, nil
	}
	return ad, nil
}

type unicastOnly struct{ io.Closer }

func BroadcastUnavailable(ad io.Closer) bool {
	_, limited := ad.(unicastOnly)
	return limited
}

type advertisementPair struct{ unicast, broadcast *advertisement }

func (p advertisementPair) Close() error { return errors.Join(p.broadcast.Close(), p.unicast.Close()) }

func advertiseBroadcast(ctx context.Context, inputPort int, reply *net.UDPConn, n *net.IPNet) (*advertisement, error) {
	ones, bits := n.Mask.Size()
	if bits != 32 || ones < 1 || ones > 30 || n.IP.To4() == nil {
		return nil, errors.New("no directed broadcast")
	}
	ip := directedBroadcast(n)
	if !localDiscoveryIP(ip) {
		return nil, errors.New("non-local broadcast")
	}
	return serveAdvertisement(ctx, inputPort, &net.UDPAddr{IP: ip, Port: reply.LocalAddr().(*net.UDPAddr).Port}, reply, n)
}

func directedBroadcast(n *net.IPNet) net.IP {
	ip, mask := n.IP.To4(), n.Mask
	return net.IPv4(ip[0]|^mask[0], ip[1]|^mask[1], ip[2]|^mask[2], ip[3]|^mask[3])
}

func advertiseAt(ctx context.Context, inputPort int, address *net.UDPAddr) (*advertisement, error) {
	return serveAdvertisement(ctx, inputPort, address, nil, nil)
}

func serveAdvertisement(ctx context.Context, inputPort int, address *net.UDPAddr, reply *net.UDPConn, network *net.IPNet) (*advertisement, error) {
	conn, err := net.ListenUDP("udp4", address)
	if err != nil {
		return nil, err
	}
	if reply == nil {
		reply = conn
	}
	a := &advertisement{conn: conn, done: make(chan struct{})}
	go func() {
		defer close(a.done)
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		defer stop()
		var buffer [256]byte
		var last time.Time
		for {
			n, sender, err := conn.ReadFromUDP(buffer[:])
			if err != nil {
				return
			}
			if network != nil && !network.Contains(sender.IP) {
				continue
			}
			request := string(buffer[:n])
			if (!sender.IP.IsPrivate() && !sender.IP.IsLoopback()) || time.Since(last) < 50*time.Millisecond || !strings.HasPrefix(request, prefix) || !validNonce(strings.TrimPrefix(request, prefix)) {
				continue
			}
			last = time.Now()
			data, _ := json.Marshal(announcement{Nonce: strings.TrimPrefix(request, prefix), Port: inputPort})
			_, _ = reply.WriteToUDP(data, sender)
		}
	}()
	return a, nil
}

func broadcastTargets(port int) ([]*net.UDPAddr, []*net.IPNet, error) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil, nil, err
	}
	var targets []*net.UDPAddr
	var networks []*net.IPNet
	for _, address := range addresses {
		network, ok := address.(*net.IPNet)
		if !ok || network.IP.To4() == nil || !network.IP.IsPrivate() || len(network.Mask) != 4 {
			continue
		}
		targets = append(targets, &net.UDPAddr{IP: directedBroadcast(network), Port: port})
		networks = append(networks, network)
		if len(targets) == 16 {
			break
		}
	}
	return targets, networks, nil
}

// Discover is bounded to 1.5s and eight candidates. Every returned address must
// still pass the caller's pinned mTLS/role/current-trust verification.
func Discover(ctx context.Context) ([]string, error) {
	targets, _, err := broadcastTargets(Port)
	if err != nil {
		return nil, err
	}
	return discoverAt(ctx, targets)
}

func discoverAt(ctx context.Context, targets []*net.UDPAddr) ([]string, error) {
	return discoverWithPrefix(ctx, targets, prefix, nil)
}

// A non-nil reply scope admits only senders on a probed subnet.
func discoverWithPrefix(ctx context.Context, targets []*net.UDPAddr, prefix string, replyNetworks []*net.IPNet) ([]string, error) {
	if len(targets) == 0 {
		return nil, ctx.Err()
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err = enableBroadcast(conn); err != nil {
		return nil, err
	}
	var nonceBytes [16]byte
	if _, err = rand.Read(nonceBytes[:]); err != nil {
		return nil, err
	}
	nonce := hex.EncodeToString(nonceBytes[:])
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline := time.Now().Add(1500 * time.Millisecond)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	request := []byte(prefix + nonce)
	var nextProbe time.Time
	seen := map[string]bool{}
	var candidates []string
	var buffer [512]byte
	for len(candidates) < 8 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		now := time.Now()
		if !now.Before(deadline) {
			return candidates, nil
		}
		// UDP probes/replies can be lost. Retry within the original budget,
		// retaining the nonce, candidate cap and duplicate filtering.
		if !now.Before(nextProbe) {
			for _, target := range targets {
				_, _ = conn.WriteToUDP(request, target)
			}
			nextProbe = now.Add(probeInterval)
		}
		readDeadline := nextProbe
		if deadline.Before(readDeadline) {
			readDeadline = deadline
		}
		var n int
		var sender *net.UDPAddr
		err = conn.SetReadDeadline(readDeadline)
		if err == nil {
			n, sender, err = conn.ReadFromUDP(buffer[:])
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if e, ok := err.(net.Error); ok && e.Timeout() {
				continue // The loop distinguishes a probe interval from final expiry.
			}
			return nil, err
		}
		if replyNetworks != nil && !slices.ContainsFunc(replyNetworks, func(network *net.IPNet) bool {
			return network.Contains(sender.IP)
		}) {
			continue
		}
		candidate, ok := decode(buffer[:n], nonce, sender.IP)
		if !ok || seen[candidate] {
			continue
		}
		seen[candidate] = true
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

func decode(data []byte, nonce string, ip net.IP) (string, bool) {
	var value announcement
	if len(data) > 256 || ip.To4() == nil || (!ip.IsPrivate() && !ip.IsLoopback()) || json.Unmarshal(data, &value) != nil || value.Nonce != nonce || !validNonce(value.Nonce) || value.Port < 1 || value.Port >= 65535 {
		return "", false
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(value.Port)), true
}
