package peerupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
}
