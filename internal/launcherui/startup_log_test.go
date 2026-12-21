package launcherui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/launcher"
)

func TestStartupLogReasonRedactsFileAndConfigDetails(t *testing.T) {
	base := t.TempDir()
	err := launcher.VerifyKit(base)
	if err == nil || !strings.Contains(err.Error(), base) {
		t.Fatal("expected wrapped manifest path")
	}
	if got := startupLogReason(err); got != "파일 없음" {
		t.Fatal("unclassified manifest error")
	}
	file := filepath.Join(base, "launcher-config.json")
	if err := os.WriteFile(file, []byte(`{"private-field-marker":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = launcher.LoadConfig(file)
	if err == nil || !strings.Contains(err.Error(), "private-field-marker") {
		t.Fatal("expected rejected config key")
	}
	if got := startupLogReason(err); got != "파일을 읽거나 검증할 수 없음" {
		t.Fatal("unclassified decoder error")
	}
	if got := startupLogReason(&os.PathError{Op: "open", Path: file, Err: os.ErrPermission}); got != "접근 권한 없음" {
		t.Fatal("unclassified permission error")
	}
}
