//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
)

func TestDeviceFileQueueStatusPreservesLegacyResponseShape(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	node := newFlowNode(t, ctx)
	manager, err := peerupdate.Open(filepath.Dir(node.control), localapi.AgentGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	node.operations.updates = manager

	client := deviceFileTestClient(t, node)
	for _, tc := range []struct {
		action    string
		wantQueue bool
	}{
		{"STATUS", false},
		{"STATUS_HISTORY", false},
		{"STATUS_PROGRESS", false},
		{"STATUS_QUEUE", true},
		{"STATUS_QUEUE_PROGRESS", true},
	} {
		t.Run(tc.action, func(t *testing.T) {
			result := deviceFileRequest(t, ctx, client, localapi.DeviceFilesRequest{Action: tc.action})
			if result.Code != "ok" {
				t.Fatal(result.Code)
			}
			data, err := json.Marshal(result.Transfers)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			if _, present := fields["queue"]; present != tc.wantQueue {
				t.Fatalf("queue presence = %t, want %t", present, tc.wantQueue)
			}
		})
	}
}

func TestThreePairedAgentsTransferFilesWithTheRoomTransportOpen(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
	defer cancel()
	left, right, living := newFlowNode(t, ctx), newFlowNode(t, ctx), newFlowNode(t, ctx)
	for i, node := range []flowNode{left, right, living} {
		generation := localapi.AgentGeneration
		if i == 0 {
			generation = peerupdate.FileTransferGeneration
		}
		m, err := peerupdate.Open(filepath.Dir(node.control), generation)
		if err != nil {
			t.Fatal(err)
		}
		node.operations.updates = m
		t.Cleanup(func() { _ = m.Close() })
	}

	ports := newDeviceFilePorts(left, living)
	room, livingPorts := ports.reserve(t), ports.reserve(t)
	roomAddress, livingAddress := room.Addr().String(), livingPorts.Addr().String()
	ports.link(t, left, right, "left", "right", roomAddress)
	ports.link(t, living, left, "living", "left", livingAddress)
	// Both incoming peers use the same address on the living-room node.
	ports.link(t, living, right, "living", "right", livingAddress)
	ports.start(t, ctx)

	leftRoom, err := prepareProductConnection(left.pairing.identities, left.pairing.trust, "right")
	if err != nil {
		t.Fatal(err)
	}
	rightRoom, err := prepareProductConnection(right.pairing.identities, right.pairing.trust, "left")
	if err != nil {
		t.Fatal(err)
	}
	roomListener, err := agent.NewListenSourceOn(room, leftRoom.tls, leftRoom.anchor)
	if err != nil {
		t.Fatal(err)
	}
	defer roomListener.Close()
	roomDial, err := agent.NewDialSource(roomAddress, rightRoom.tls, time.Second, rightRoom.anchor)
	if err != nil {
		t.Fatal(err)
	}
	type connected struct {
		conn agent.Connection
		err  error
	}
	accepted := make(chan connected, 1)
	go func() {
		conn, err := roomListener.Next(ctx)
		accepted <- connected{conn, err}
	}()
	roomRight, err := dialBeforeListenRound(ctx, roomDial.Next, roomListener.PreAuthMetrics)
	if err != nil {
		t.Fatal(err)
	}
	defer roomRight.Close()
	roomLeft := <-accepted
	if roomLeft.err != nil {
		t.Fatal(roomLeft.err)
	}
	defer roomLeft.conn.Close()
	pulse := func() {
		t.Helper()
		payload, err := transport.EncodeHeartbeatPayload("room-link")
		if err != nil {
			t.Fatal(err)
		}
		if err := roomRight.WriteFrameContext(ctx, transport.Frame{Kind: transport.MessageHeartbeat, Payload: payload}); err != nil {
			t.Fatal("room transport stopped", err)
		}
		got, err := roomLeft.conn.ReadFrame()
		if err != nil || got.Kind != transport.MessageHeartbeat || !bytes.Equal(got.Payload, payload) {
			t.Fatal("room heartbeat did not arrive on the original stream", got.Kind, err)
		}
	}

	for i, tc := range []struct {
		source, dest           flowNode
		sourceAlias, destAlias string
	}{
		{left, living, "left", "living"},
		{right, living, "right", "living"},
		{living, left, "living", "left"},
		{living, right, "living", "right"},
	} {
		name := fmt.Sprintf("room file %d.txt", i)
		data := bytes.Repeat([]byte(name+" · 자료\n"), 8192)
		if i == 1 {
			data = bytes.Repeat([]byte{0xf0, 0x57, 0xaa, 0x18}, (3<<20)/4+2)
		}
		if i == 3 {
			data = nil // A zero-byte file still requires acceptance and a receipt.
		}
		source := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(source, data, 0600); err != nil {
			t.Fatal(err)
		}
		src := deviceFileTestClient(t, tc.source)
		dst := deviceFileTestClient(t, tc.dest)
		destID := deviceFileTestPeer(t, tc.source, tc.destAlias)
		sourceID := deviceFileTestPeer(t, tc.dest, tc.sourceAlias)
		waitDeviceFile(t, ctx, "capability for "+tc.destAlias, func() bool {
			return tc.source.operations.updates.InspectWorkspace(destID, time.Now()).Capabilities.DeviceFiles
		})
		offer := deviceFileRequest(t, ctx, src, localapi.DeviceFilesRequest{Action: "SEND", Peer: destID, Path: source})
		if offer.Code != "ok" || offer.Transfers.Outgoing == nil {
			t.Fatal("could not offer", tc.sourceAlias, tc.destAlias, offer.Code)
		}
		id := offer.Transfers.Outgoing.ID
		if i == 1 {
			result, err := tc.source.operations.ReleaseClaim(ctx, "test-claim", 603, "", true)
			if err != nil || result.Code != "file_transfer_busy" {
				t.Fatal("release claim passed through during an active file offer", result.Code, err)
			}
		}
		waitDeviceFile(t, ctx, "consent pending", func() bool {
			status := deviceFileRequest(t, ctx, dst, localapi.DeviceFilesRequest{Action: "STATUS"})
			for _, job := range status.Transfers.Incoming {
				if job.ID == id && job.Peer == sourceID && job.State == "WAITING" && job.Bytes == int64(len(data)) {
					return true
				}
			}
			return false
		})
		folder := t.TempDir()
		path := filepath.Join(folder, "Krasis Received", name)
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("file appeared before consent", err)
		}
		pulse()
		result := deviceFileRequest(t, ctx, dst, localapi.DeviceFilesRequest{Action: "ACCEPT", Peer: sourceID, ID: id, Path: folder})
		if result.Code != "ok" {
			t.Fatal("could not accept", result.Code)
		}
		pulse()
		if i == 1 {
			waitDeviceFile(t, ctx, "verified intermediary offset", func() bool {
				status := deviceFileRequest(t, ctx, dst, localapi.DeviceFilesRequest{Action: "STATUS_PROGRESS"})
				for _, job := range status.Transfers.Incoming {
					if job.ID == id && job.State == "RECEIVING" && job.Verified != nil && *job.Verified >= 1<<20 && *job.Verified < job.Bytes {
						return true
					}
				}
				return false
			})
			pulse()
		}
		waitDeviceFile(t, ctx, "sender receipt", func() bool {
			status := deviceFileRequest(t, ctx, src, localapi.DeviceFilesRequest{Action: "STATUS"})
			return status.Transfers.Outgoing != nil && status.Transfers.Outgoing.ID == id && status.Transfers.Outgoing.State == "COMPLETED"
		})
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
			t.Fatal("saved file does not match source", err)
		}
		if tc.destAlias != "left" {
			history := deviceFileRequest(t, ctx, dst, localapi.DeviceFilesRequest{Action: "STATUS_HISTORY"}).Transfers
			if history.HistoryUnavailable || len(history.History) == 0 {
				t.Fatal("receive history missing", history)
			}
			record := history.History[0]
			if record.ID != id || record.Peer != sourceID || record.State != "COMPLETED" || filepath.Join(record.Directory, record.Name) != path {
				t.Fatalf("unexpected receive history: %+v", record)
			}
		}
		pulse()
		if i == 1 {
			claim, err := tc.source.operations.ReleaseClaim(ctx, "test-claim", 603, "", true)
			if err != nil || claim.Code != "release_claimed" {
				t.Fatal("release was not eligible after transfer completion", claim.Code, err)
			}
			release, err := tc.source.operations.ReleaseClaim(ctx, "test-claim", 603, "", false)
			if err != nil || release.Code != "release_released" {
				t.Fatal("could not roll back the release claim", release.Code, err)
			}
		}
		t.Logf("%s → %s saved %d bytes; room transport still carries heartbeats", tc.sourceAlias, tc.destAlias, len(data))
	}
}

func (p *deviceFilePorts) link(t *testing.T, listener, connector flowNode, listenAlias, connectAlias, address string) {
	t.Helper()
	now := time.Now()
	for _, pair := range []struct {
		local, remote flowNode
		role          transport.AuthenticatedPeerRole
		alias, edge   string
	}{
		{listener, connector, transport.AuthenticatedPeerConnector, connectAlias, "RIGHT"},
		{connector, listener, transport.AuthenticatedPeerListener, listenAlias, "LEFT"},
	} {
		cert, err := pair.remote.pairing.identities.OpenTransport(pair.role, now)
		if err != nil {
			t.Fatal(err)
		}
		peer, err := transport.AuthenticatedPeerFromCertificate(cert.Leaf)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pair.local.pairing.trust.ImportWithCertificate(peer, cert.Leaf.Raw, pair.alias, true, now); err != nil {
			t.Fatal(err)
		}
		if _, err := pair.local.pairing.trust.SetConnection(pair.alias, truststore.ConnectionSettings{Address: address, Edge: pair.edge}); err != nil {
			t.Fatal(err)
		}
	}
	if listener.operations.updates == nil && connector.operations.updates == nil {
		return
	} // Pairing-only preview.
	p.routes = append(p.routes, deviceFileRoute{listener, connectAlias}, deviceFileRoute{connector, listenAlias})
}

type deviceFileRoute struct {
	node  flowNode
	alias string
}

// Finish all trust writes before any authenticated worker starts reading.
// Start all routes before waiting so each one shares the same test deadline.
func (p *deviceFilePorts) start(t *testing.T, ctx context.Context) {
	t.Helper()
	for _, item := range p.routes {
		profile, err := prepareProductConnection(item.node.pairing.identities, item.node.pairing.trust, item.alias)
		if err != nil {
			t.Fatal(err)
		}
		item.node.operations.runUpdates(ctx, item.alias, profile, item.node.pairing.trust)
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for _, item := range p.routes {
		peer := deviceFileTestPeer(t, item.node, item.alias)
		for {
			manager := item.node.operations.updates
			v := manager.InspectWorkspace(peer, time.Now())
			if v.Online && v.Capabilities.DeviceFiles {
				break
			}
			select {
			case <-ctx.Done():
				info := manager.InspectPeer(peer, time.Now())
				t.Fatalf("management route to %s: %v; phase=%s generation=%d last=%v features=%+v", item.alias, ctx.Err(), info.State, info.Generation, v.LastSeen, v.Capabilities)
			case <-tick.C:
			}
		}
	}
}

// Keep both sockets bound until ownership passes to the real listeners.
// A shared management address is consumed once, regardless of peer count.
type deviceFilePorts struct {
	routes  []deviceFileRoute
	mu      sync.Mutex
	pending map[string]net.Listener
}

func newDeviceFilePorts(nodes ...flowNode) *deviceFilePorts {
	p := &deviceFilePorts{pending: make(map[string]net.Listener)}
	for _, node := range nodes {
		node.operations.updates.BindManagement = p.take
	}
	return p
}

func (p *deviceFilePorts) take(address string) (net.Listener, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.pending[address]; l != nil {
		delete(p.pending, address)
		return l, nil
	}
	return nil, fmt.Errorf("no reserved management socket for %s", address)
}

func (p *deviceFilePorts) reserve(t *testing.T) net.Listener {
	t.Helper()
	for range 12 {
		input, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := input.Addr().(*net.TCPAddr).Port
		if port < 65535 {
			address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port+1))
			if aux, err := net.Listen("tcp4", address); err == nil {
				p.mu.Lock()
				p.pending[address] = aux
				p.mu.Unlock()
				t.Cleanup(func() {
					input.Close()
					if unused, err := p.take(address); err == nil {
						unused.Close()
					}
				})
				return input
			}
		}
		input.Close()
	}
	t.Fatal("could not reserve adjacent test ports")
	return nil
}

func deviceFileTestClient(t *testing.T, node flowNode) *localapi.Client {
	t.Helper()
	client, err := localapi.OpenClient(node.control)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func deviceFileTestPeer(t *testing.T, node flowNode, name string) string {
	t.Helper()
	profile, err := node.pairing.trust.Connection(name)
	if err != nil {
		t.Fatal(err)
	}
	return profile.Fingerprint
}

func deviceFileRequest(t *testing.T, ctx context.Context, client *localapi.Client, request localapi.DeviceFilesRequest) localapi.DeviceFilesResult {
	t.Helper()
	value, err := client.DeviceFiles(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func waitDeviceFile(t *testing.T, ctx context.Context, label string, ready func() bool) {
	t.Helper()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for !ready() {
		select {
		case <-ctx.Done():
			t.Fatalf("%s: %v", label, ctx.Err())
		case <-tick.C:
		}
	}
}
