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

	roomAddress, livingAddress := deviceFileTestAddress(t), deviceFileTestAddress(t)
	linkDeviceFilePeers(t, ctx, left, right, "left", "right", roomAddress)
	linkDeviceFilePeers(t, ctx, living, left, "living", "left", livingAddress)
	// Both incoming peers use the same address on the living-room node.
	linkDeviceFilePeers(t, ctx, living, right, "living", "right", livingAddress)

	leftRoom, err := prepareProductConnection(left.pairing.identities, left.pairing.trust, "right")
	if err != nil {
		t.Fatal(err)
	}
	rightRoom, err := prepareProductConnection(right.pairing.identities, right.pairing.trust, "left")
	if err != nil {
		t.Fatal(err)
	}
	roomListener, err := agent.NewListenSource(roomAddress, leftRoom.tls, leftRoom.anchor)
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

func linkDeviceFilePeers(t *testing.T, ctx context.Context, listener, connector flowNode, listenAlias, connectAlias, address string) {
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
	for _, item := range []struct {
		node  flowNode
		alias string
	}{{listener, connectAlias}, {connector, listenAlias}} {
		profile, err := prepareProductConnection(item.node.pairing.identities, item.node.pairing.trust, item.alias)
		if err != nil {
			t.Fatal(err)
		}
		item.node.operations.runUpdates(ctx, item.alias, profile, item.node.pairing.trust)
	}
}

func deviceFileTestAddress(t *testing.T) string {
	t.Helper()
	for range 12 {
		input, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := input.Addr().(*net.TCPAddr).Port
		if port < 65535 {
			aux, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port+1)))
			if err == nil {
				aux.Close()
				input.Close()
				return input.Addr().String()
			}
		}
		input.Close()
	}
	t.Fatal("could not reserve adjacent test ports")
	return ""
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
