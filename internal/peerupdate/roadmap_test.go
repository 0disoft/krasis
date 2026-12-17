package peerupdate

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestQueueCoalescesMaintenanceWake(t *testing.T) {
	m := new(Manager)
	m.files.queueWake = make(chan struct{}, 1)
	for range 100 {
		m.ReleaseFilesForMaintenance()
	}
	if len(m.files.queueWake) != 1 {
		t.Fatal("lost wake")
	}
}
func TestFileContractAcrossDowngrade(t *testing.T) {
	for _, g := range []int{FileTransferGeneration - 1, FileTransferGeneration, FileResumeGeneration, filePacingGeneration, FileBatchGeneration, LargeFileGeneration, LargeFileGeneration + 1} {
		c := PeerCapabilities{DeviceFiles: true, DeviceFileResume: true, DeviceFileBatch: true, DeviceFilePacing: true, DeviceFileLarge: true}
		c.limitFiles(g)
		if c.DeviceFiles != (g >= FileTransferGeneration) || c.DeviceFileResume != (g >= FileResumeGeneration) || c.DeviceFileBatch != (g >= FileBatchGeneration) || c.DeviceFilePacing != (g >= filePacingGeneration) || c.DeviceFileLarge != (g >= LargeFileGeneration) {
			t.Fatal(g, c)
		}
		c.limitFiles(FileTransferGeneration - 1)
		c.limitFiles(LargeFileGeneration)
		if c != (PeerCapabilities{}) {
			t.Fatal("upgrade inferred absent hints", c)
		}
	}
}

func TestNameOfferScope(t *testing.T) {
	m := new(Manager)
	now, peer := time.Now(), strings.Repeat("a", 64)
	if m.OfferName(peer, "example.org", now) || !m.OfferName(peer, "PC", now) || m.recoverySuggestion(peer, now) != "pc.local" || m.recoverySuggestion("other", now) != "" || m.recoverySuggestion(peer, now.Add(2*time.Minute)) != "" {
		t.Fatal("name invitation escaped scope")
	}
	var c PeerCapabilities
	if json.Unmarshal([]byte(`{"recoveryName":"other.org","deviceFiles":true}`), &c) != nil || c.RecoveryName != "" || !c.DeviceFiles {
		t.Fatal(c)
	}
	m.generation = LargeFileGeneration
	m.peers = peerDirectory{peer: peerObservation{at: now, info: PeerInfo{Generation: LargeFileGeneration, Features: c}}}
	if m.FeatureReport(peer, now).Files != "supported" || m.FeatureReport(peer, now.Add(8*time.Second)).Files != "unknown" {
		t.Fatal("stale report")
	}
}
