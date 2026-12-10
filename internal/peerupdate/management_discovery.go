package peerupdate

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"time"
)

func (m *Manager) runManagementConnector(ctx context.Context, saved, peer string, cfg *tls.Config, authorized func() bool, discover func(context.Context, string) ([]string, error)) {
	var lastDiscovery time.Time
	address := saved
	for address != "" && ctx.Err() == nil {
		address = m.runManagementAt(ctx, address, peer, cfg, authorized, func(ctx context.Context, client *http.Client, failed string) string {
			if ctx.Err() != nil || !authorized() || !managementLANAddress(saved) ||
				cfg.VerifyConnection == nil || time.Since(lastDiscovery) < 15*time.Second {
				return ""
			}
			lastDiscovery = time.Now()
			address := m.findManagementAddress(ctx, client, saved, failed, peer, authorized, discover)
			if address != "" {
				m.event("management_address_recovered")
			}
			return address
		})
	}
}

// A hint lives only in this management worker. Normal file and clipboard lanes
// restart against the verified route with their existing identities and jobs.
func (m *Manager) findManagementAddress(ctx context.Context, client *http.Client, saved, failed, peer string, authorized func() bool, discover func(context.Context, string) ([]string, error)) string {
	_, originalPort, _ := net.SplitHostPort(saved)
	try := func(candidate string) bool {
		_, port, _ := net.SplitHostPort(candidate)
		if ctx.Err() != nil || !authorized() || candidate == failed || port != originalPort || !managementLANAddress(candidate) {
			return false
		}
		attempt, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		data, _ := json.Marshal(m.info(peer))
		req, err := http.NewRequestWithContext(attempt, http.MethodPost, "https://"+candidate+"/v2/status", bytes.NewReader(data))
		if err != nil {
			return false
		}
		req.Header.Set("Content-Type", "application/json")
		// The same paired TLS verifier must pass before HTTP can be sent.
		response, err := client.Do(req)
		if err != nil {
			return false
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false
		}
		_, err = readPeerInfo(response.Body)
		return err == nil && attempt.Err() == nil && authorized()
	}
	if try(saved) {
		return saved
	}
	hints, err := discover(ctx, originalPort)
	if err != nil {
		return ""
	}
	for _, candidate := range hints[:min(len(hints), 8)] {
		if candidate != saved && try(candidate) {
			return candidate
		}
	}
	return ""
}

func managementLANAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	return err == nil && ip.To4() != nil && (ip.IsPrivate() || ip.IsLoopback())
}
