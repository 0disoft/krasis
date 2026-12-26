//go:build linux || windows

package peerupdate

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/peercredentials"
)

func TestReceivedFilesRecordTerminalResultsAndSurviveAgentRestart(t *testing.T) {
	base := t.TempDir()
	if _, err := peercredentials.ProtectSecurityDirectory(base); err != nil {
		t.Fatal(err)
	}
	m, err := Open(base, receivedHistoryGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	peer := strings.Repeat("a", 64)
	authorized := func() bool { return true }
	folder := t.TempDir()
	content := []byte("verified bytes")
	var offers []FileOffer
	for _, state := range []string{fileDone, fileFailed, fileDeclined, fileCanceled} {
		offer := deviceFileTestOffer(content)
		if state == fileFailed {
			offer.Name = "bad-hash.txt"
		}
		offers = append(offers, offer)
		m.files.updateFromPeer(peer, fileFrame{Offer: &offer})
		switch state {
		case fileCanceled:
			m.files.updateFromPeer(peer, fileFrame{})
		case fileDeclined:
			if code := m.DecideFile(peer, offer.ID, "DECLINE", "", authorized); code != "ok" {
				t.Fatal(code)
			}
		default:
			if code := m.DecideFile(peer, offer.ID, "ACCEPT", folder, authorized); code != "ok" {
				t.Fatal(code)
			}
			j, dir := m.files.beginFileReceive(peer, offer.ID)
			payload := content
			if state == fileFailed {
				payload = bytes.Repeat([]byte("x"), len(content))
			}
			if got := m.files.receiveFile(context.Background(), j, dir, bytes.NewReader(payload), offer.Bytes, authorized); got != (state == fileDone) {
				t.Fatalf("state %s, received %t", state, got)
			}
		}
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(base, receivedHistoryGeneration+1)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	status := upgraded.FileTransfersWithHistory()
	if status.HistoryUnavailable || len(status.History) != len(offers) || len(status.Incoming) != 0 {
		t.Fatalf("unexpected restart status %+v", status)
	}
	for i, want := range []string{fileCanceled, fileDeclined, fileFailed, fileDone} {
		item := status.History[i]
		validLocation := item.Directory == ""
		if want == fileDone {
			data, err := os.ReadFile(filepath.Join(item.Directory, item.Name))
			validLocation = err == nil && bytes.Equal(data, content)
		}
		if item.State != want || item.ID != offers[len(offers)-1-i].ID || item.Peer != peer || !validLocation || item.FinishedMillis <= 0 {
			t.Fatalf("unexpected item %+v, want %s", item, want)
		}
	}
	if old := upgraded.FileTransfers(); old.History != nil || old.HistoryUnavailable {
		t.Fatal("legacy status exposed private history fields")
	}
}

func TestUnreadableReceivedHistoryDoesNotRewriteTheExistingFile(t *testing.T) {
	base := t.TempDir()
	if _, err := peercredentials.ProtectSecurityDirectory(base); err != nil {
		t.Fatal(err)
	}
	before, err := Open(base, receivedHistoryGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close()
	if before.files.history.directory == nil {
		t.Fatal("received history directory unavailable")
	}
	original := []byte(`{"futureFormat":true}`)
	writeErr := replaceFileState(before.files.history.directory, receivedHistoryName, original)
	if err := errors.Join(writeErr, before.Close()); err != nil {
		t.Fatal(err)
	}
	m, err := Open(base, receivedHistoryGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	offer := deviceFileTestOffer(nil)
	m.files.history.record(FileTransferJob{ID: offer.ID, Peer: strings.Repeat("a", 64), Name: offer.Name, State: fileFailed})
	status := m.FileTransfersWithHistory()
	if !status.HistoryUnavailable || len(status.History) != 1 {
		t.Fatal(status)
	}
	if got, err := os.ReadFile(filepath.Join(m.path, receivedHistoryName)); err != nil || !bytes.Equal(got, original) {
		t.Fatal("failed load overwrote existing history", err)
	}
}

func TestReceivedHistoryWriteRecoveryWithoutAnotherTransfer(t *testing.T) {
	for _, mode := range []string{"worker", "shutdown", "persistent"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			m := openFileAgentGeneration(t, base, FileQueueGeneration)
			path := filepath.Join(m.path, receivedHistoryName)
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			peer := strings.Repeat("a", 64)
			offer := deviceFileTestOffer([]byte("test"))
			m.files.updateFromPeer(peer, fileFrame{Offer: &offer})
			if code := m.DecideFile(peer, offer.ID, "DECLINE", "", func() bool { return true }); code != "ok" {
				t.Fatal(code)
			}
			before := m.FileTransfersWithHistory()
			if !before.HistoryUnavailable || len(before.History) != 1 || before.History[0].State != fileDeclined {
				t.Fatal(before)
			}
			if mode == "persistent" {
				if err := m.Close(); err == nil {
					t.Fatal("lost final history write error")
				}
				return
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if mode == "worker" {
				m.runNextQueuedFile(context.Background(), func(context.Context, string) bool { t.Fatal("unexpected transfer"); return false })
				if m.FileTransfersWithHistory().HistoryUnavailable {
					t.Fatal("worker did not flush history")
				}
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			got := openFileAgentGeneration(t, base, FileQueueGeneration).FileTransfersWithHistory()
			if got.HistoryUnavailable || len(got.History) != 1 || got.History[0] != before.History[0] {
				t.Fatalf("history changed after restart: %+v", got)
			}
		})
	}
}
