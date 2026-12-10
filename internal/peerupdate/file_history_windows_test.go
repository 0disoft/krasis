package peerupdate

import (
	"os"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

func TestReceivedHistoryAllowsWindowsUpdateStagingAndLaunchPin(t *testing.T) {
	base := t.TempDir()
	if _, err := peercredentials.ProtectSecurityDirectory(base); err != nil {
		t.Fatal(err)
	}
	m, err := Open(base, receivedHistoryGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	stageRoot, err := os.OpenRoot(m.path)
	if err != nil {
		t.Fatal("open update directory for staging:", err)
	}
	if err := stageRoot.Close(); err != nil {
		t.Fatal(err)
	}
	pin, err := securefs.OpenPinnedReadDirectory(m.path)
	if err != nil {
		t.Fatal("pin update directory for launch:", err)
	}
	defer pin.Close()
	job := FileTransferJob{ID: strings.Repeat("b", 32), Peer: strings.Repeat("a", 64), Name: "fixture.txt", State: fileDeclined}
	m.files.history.record(job)
	job.ID = strings.Repeat("c", 32)
	m.files.history.record(job)
	items, err := readReceivedHistory(m.files.history.directory)
	if err != nil || len(items) != 2 || items[0].FileTransferJob != job {
		t.Fatalf("history was not replaced while the directory was pinned: %+v, %v", items, err)
	}
}
