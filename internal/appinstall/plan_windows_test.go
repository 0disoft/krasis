//go:build windows

package appinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/launchrecord"
)

func TestRecoverySetupAdvancesAfterInterruptedLaunchRegistration(t *testing.T) {
	const failedGeneration = 549
	base := t.TempDir()
	previousRevision := strings.Repeat("a", 40)
	previousUI := registrationImage(t)
	if err := launchrecord.Register(base, previousUI, failedGeneration-1, previousRevision); err != nil {
		t.Fatal(err)
	}
	dir, _, err := directory(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()

	// Setup committed N's receipt before reaching launch registration.
	failed := Receipt{Schema: Schema, Generation: failedGeneration, Revision: strings.Repeat("b", 40), Folders: []string{strings.Repeat("b", 32)}}
	body, err := json.Marshal(failed)
	if err != nil {
		t.Fatal(err)
	}
	if err := replace(dir, "installation.json", body); err != nil {
		t.Fatal(err)
	}

	source := filepath.Join(t.TempDir(), "setup.exe")
	if err := os.WriteFile(source, []byte("setup fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	older := Receipt{Schema: Schema, Generation: failedGeneration - 1, Revision: previousRevision, Folders: []string{strings.Repeat("a", 32)}}
	if err := validateInstallHistory(base, older.Generation); err != nil {
		t.Fatal("the launch record still points to the known-good generation", err)
	}
	if _, err := prepareInstallPlan(context.Background(), dir, source, older, nil, nil, nil); !errors.Is(err, ErrOlder) {
		t.Fatal("the receipt must reject reinstalling the previous setup", err)
	}

	recovery := Receipt{Schema: Schema, Generation: failedGeneration + 1, Revision: strings.Repeat("c", 40), Folders: []string{strings.Repeat("c", 32)}}
	if err := validateInstallHistory(base, recovery.Generation); err != nil {
		t.Fatal("launch history rejected forward recovery", err)
	}
	plan, err := prepareInstallPlan(context.Background(), dir, source, recovery, nil, nil, nil)
	if err != nil {
		t.Fatal("installation receipt rejected forward recovery", err)
	}
	if len(plan.receipt.Folders) != 2 || plan.receipt.Folders[0] != recovery.Folders[0] || plan.receipt.Folders[1] != failed.Folders[0] {
		t.Fatal("recovery did not retain installed folder ownership", plan.receipt.Folders)
	}

	recoveryUI := registrationImage(t)
	noOSRegistration := func(string, bool) error { return nil }
	if err := registerInstalledLaunch(base, recoveryUI, plan.receipt.Generation, plan.receipt.Revision, false, noOSRegistration, noOSRegistration); err != nil {
		t.Fatal("could not register the recovery image", err)
	}
	current, err := launchrecord.Load(base)
	if err != nil || current.Generation != recovery.Generation || current.Revision != recovery.Revision || current.Executable != recoveryUI {
		t.Fatal("launch record did not advance to the recovery image", current, err)
	}
	if err := validateInstallHistory(base, failedGeneration); !errors.Is(err, ErrOlder) {
		t.Fatal("the recovery launch record must reject the failed generation", err)
	}
}

func TestInstallPreflightDoesNotCloseProductOnBadReceiptSourceOrCancellation(t *testing.T) {
	for _, scenario := range []string{"malformed", "oversized", "newer", "folder_limit", "missing_source", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			base := t.TempDir()
			dir, _, err := directory(base)
			if err != nil {
				t.Fatal(err)
			}
			defer dir.Close()
			source := filepath.Join(t.TempDir(), "setup.exe")
			if err := os.WriteFile(source, []byte("source bytes"), 0600); err != nil {
				t.Fatal(err)
			}
			next := Receipt{Schema: Schema, Generation: 251, Revision: strings.Repeat("a", 40), Folders: []string{strings.Repeat("b", 32)}}
			ctx := context.Background()
			var previous []byte
			switch scenario {
			case "malformed":
				previous = []byte("{}")
			case "oversized":
				previous = []byte(strings.Repeat(" ", 8193))
			case "newer":
				old := next
				old.Generation = 252
				previous, _ = json.Marshal(old)
			case "folder_limit":
				old := next
				old.Folders = nil
				for i := range maxInstallFolders {
					old.Folders = append(old.Folders, fmt.Sprintf("%032x", i))
				}
				previous, _ = json.Marshal(old)
			case "missing_source":
				source = filepath.Join(filepath.Dir(source), "absent.exe")
			case "cancelled":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			}
			if previous != nil {
				if err := replace(dir, "installation.json", previous); err != nil {
					t.Fatal(err)
				}
			}
			stops := 0
			_, err = prepareInstallPlan(ctx, dir, source, next, nil, nil, func() (io.Closer, error) { stops++; return &shutdownLease{}, nil })
			if err == nil || stops != 0 {
				t.Fatal("preflight stopped usable product", scenario, err, stops)
			}
			wantStage := "receipt_preflight"
			if scenario == "missing_source" {
				wantStage = "source_preflight"
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("lost missing-source error", err)
				}
			}
			if InstallationStage(err) != wantStage {
				t.Fatal("wrong preflight failure stage", InstallationStage(err), wantStage)
			}
			if previous != nil {
				data, e := read(dir, "installation.json", 8193)
				if e != nil || string(data) != string(previous) {
					t.Fatal("receipt was changed", e)
				}
			}
		})
	}
}

func TestInstallUsesPreflightSourceSnapshotAndReleasesCancelledShutdownLease(t *testing.T) {
	for _, cancelDuringStop := range []bool{false, true} {
		dir, _, err := directory(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(t.TempDir(), "setup.exe")
		if err := os.WriteFile(source, []byte("verified preflight bytes"), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		lease := &shutdownLease{}
		next := Receipt{Schema: Schema, Generation: 251, Revision: strings.Repeat("a", 40), Folders: []string{strings.Repeat("b", 32)}}
		plan, err := prepareInstallPlan(ctx, dir, source, next, nil, nil, func() (io.Closer, error) {
			if e := os.Remove(source); e != nil {
				t.Fatal(e)
			}
			if cancelDuringStop {
				cancel()
			}
			return lease, nil
		})
		if cancelDuringStop {
			if !errors.Is(err, context.Canceled) || !lease.closed {
				t.Fatal("cancelled shutdown lease leaked", err)
			}
		} else {
			if err != nil || string(plan.setup) != "verified preflight bytes" || plan.idle != lease || lease.closed {
				t.Fatal("preflight snapshot discarded", plan, err)
			}
			plan.idle.Close()
		}
		cancel()
		dir.Close()
	}
}

func TestInstallUpgradesAfterSixtyFourGenerationsWithoutDroppingRollbackOwnership(t *testing.T) {
	dir, _, err := directory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	old := Receipt{Schema: Schema, Generation: 499, Revision: strings.Repeat("a", 40)}
	for i := range 64 {
		old.Folders = append(old.Folders, fmt.Sprintf("%032x", i))
	}
	body, _ := json.Marshal(old)
	if err := replace(dir, "installation.json", body); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "setup.exe")
	if err := os.WriteFile(source, []byte("verified next setup"), 0600); err != nil {
		t.Fatal(err)
	}
	next := Receipt{Schema: Schema, Generation: 501, Revision: strings.Repeat("b", 40), Folders: []string{strings.Repeat("f", 32)}}
	plan, err := prepareInstallPlan(context.Background(), dir, source, next, nil, nil, nil)
	if err != nil || len(plan.receipt.Folders) != 65 || plan.receipt.Folders[1] != old.Folders[0] || plan.receipt.Folders[64] != old.Folders[63] {
		t.Fatal("65th upgrade blocked or discarded previous installed folders", err)
	}
	data, err := read(dir, "installation.json", 8192)
	if err != nil || string(data) != string(body) {
		t.Fatal("preflight published or removed history before installation", err)
	}
}
