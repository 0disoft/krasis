package peerupdate

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClipboardSelectionWriteFailurePreservesSelection(t *testing.T) {
	for _, old := range []string{"", strings.Repeat("a", 64)} {
		m := testManager(t)
		m.generation = 70
		if old != "" {
			if _, err := m.EnableClipboardPeer(old); err != nil {
				t.Fatal(err)
			}
		}
		next := strings.Repeat("b", 64)
		if old != "" {
			next = ""
		}
		fault := errors.New("file replacement failed")
		err := m.persistClipboardSelection(next, func(name, value string) error {
			if name == clipboardSettings[1] {
				return fault
			}
			return m.writeClipboardSetting(name, value)
		})
		if !errors.Is(err, fault) || m.ClipboardPeer() != old {
			t.Fatal("lost original outcome", err)
		}
		for _, name := range clipboardSettings {
			b, err := m.root.ReadFile(name)
			if old == "" && !errors.Is(err, os.ErrNotExist) || old != "" && (err != nil || string(b) != old) {
				t.Fatalf("rollback of %s: %q, %v", name, b, err)
			}
		}
		reopened, err := Open(filepath.Dir(m.path), 70)
		if err != nil {
			t.Fatal(err)
		}
		if reopened.ClipboardPeer() != old {
			t.Fatal("reopening changed selection")
		}
		reopened.Close()
	}
}

// Leave the files exactly as they were after the first successful rename of
// a disable, then open a new manager through the normal startup path.
func TestOpenRecoversInterruptedClipboardSelection(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		blockRecovery bool
	}{
		{name: "immediate_recovery"},
		{name: "retry_after_failed_recovery", blockRecovery: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			m := testManager(t)
			m.generation = 70
			old := strings.Repeat("a", 64)
			if _, err := m.EnableClipboardPeer(old); err != nil {
				t.Fatal(err)
			}
			interrupted := errors.New("simulated process stop")
			func() {
				defer func() {
					if recover() != interrupted {
						t.Fatal("operation did not stop after first rename")
					}
				}()
				_ = m.persistClipboardSelection("", func(name, value string) error {
					if name == clipboardSettings[1] {
						panic(interrupted)
					}
					return m.writeClipboardSetting(name, value)
				})
			}()
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			if scenario.blockRecovery {
				// A directory at the media marker prevents replacing that marker,
				// even when the test runs as a privileged user.
				marker := filepath.Join(m.path, clipboardSettings[1])
				journal := filepath.Join(m.path, clipboardUndo)
				undo, err := os.ReadFile(journal)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(marker); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(marker, 0700); err != nil {
					t.Fatal(err)
				}
				partial, err := Open(filepath.Dir(m.path), 70)
				if partial != nil {
					partial.Close()
					t.Fatal("startup exposed partially restored clipboard consent")
				}
				if err == nil {
					t.Fatal("startup did not report failed recovery")
				}
				retained, err := os.ReadFile(journal)
				if err != nil || !bytes.Equal(retained, undo) {
					t.Fatalf("failed recovery lost original undo: %v", err)
				}
				if err := os.Remove(marker); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := Open(filepath.Dir(m.path), 70)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			if reopened.ClipboardPeer() != old || !reopened.clipboard.filesAllowed || !reopened.clipboard.imageAllowed {
				t.Fatal("lost previously committed selection")
			}
			if _, err := reopened.root.Stat(clipboardUndo); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("undo retained", err)
			}
			if ok, err := reopened.ClearClipboardPeer(old); !ok || err != nil {
				t.Fatal("retry failed", err)
			}
		})
	}
}

func TestTextSessionCannotReplacePeerOrPersistMedia(t *testing.T) {
	m := testManager(t)
	m.generation = 634
	p := strings.Repeat("a", 64)
	if ok, err := m.EnableSessionText(p); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if selected, _, _, _, scope := m.DesktopClipboardPolicy(time.Now()); selected != p || scope != "session" {
		t.Fatal("wrong active scope", scope)
	}
	if ok, _ := m.EnableSessionText(strings.Repeat("b", 64)); ok {
		t.Fatal("peer replaced")
	}
	if m.clipboard.imageAllowed || m.clipboard.filesAllowed {
		t.Fatal("media consent granted")
	}
	if _, err := m.reserveClipboardLocal(p, "png"); err == nil {
		t.Fatal("image allowed")
	}
	other, err := Open(filepath.Dir(m.path), 634)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if other.ClipboardPeer() != "" {
		t.Fatal("session consent persisted")
	}
}

func TestPersistentClipboardScopes(t *testing.T) {
	for _, scope := range []string{"text", "images"} {
		t.Run(scope, func(t *testing.T) {
			m := testManager(t)
			m.generation = 634
			peer := strings.Repeat("a", 64)
			if ok, err := m.EnableRestrictedClipboard(peer, scope); !ok || err != nil {
				t.Fatal(err)
			}
			if ok, _ := m.EnableRestrictedClipboard(strings.Repeat("b", 64), scope); ok {
				t.Fatal("replaced active selection")
			}
			for _, gen := range []int{633, 634, 635} {
				var restored clipboardState
				if err := restored.loadConsent(m.root, gen); err != nil {
					t.Fatal(err)
				}
				if gen == 633 {
					if restored.peer != "" || restored.imageAllowed || restored.filesAllowed {
						t.Fatal("legacy consent widened")
					}
				} else if restored.scope != scope || restored.peer != peer || restored.imageAllowed != (scope == "images") || restored.filesAllowed {
					t.Fatal("restored wrong grant", gen)
				}
			}
			if _, err := m.reserveClipboardLocal(peer, "files"); err == nil {
				t.Fatal("files allowed")
			}
			if ok, err := m.ClearClipboardPeer(peer); !ok || err != nil {
				t.Fatal(err)
			}
			var restored clipboardState
			if err := restored.loadConsent(m.root, 634); err != nil || restored.peer != "" {
				t.Fatal("grant survived revocation", err)
			}
			if err := m.SetClipboardPeer(peer); err != nil {
				t.Fatal(err)
			}
			if err := restored.loadConsent(m.root, 634); err != nil || !restored.filesAllowed || !restored.imageAllowed || restored.scope != "" {
				t.Fatal("ordinary consent broken", err)
			}
		})
	}
}
