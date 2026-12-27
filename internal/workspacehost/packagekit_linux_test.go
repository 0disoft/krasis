//go:build linux

package workspacehost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestKrasisAPTCandidate(t *testing.T) {
	const next = "krasis-workspace;0.9.4~preview.g582-1;amd64;" + krasisAPTOrigin
	events := []packageEvent{
		{ID: "krasis-workspace;0.9.4~preview.g999-1;amd64;other-origin"},
		{ID: "krasis-workspace;0.9.4~preview.g999-1;arm64;" + krasisAPTOrigin},
		{ID: "krasis-workspace;0.9.4~preview.g580-1;amd64;" + krasisAPTOrigin},
		{ID: next},
	}
	id, generation, err := krasisAPTCandidate(events, 581)
	if err != nil || id != next || generation != 582 {
		t.Fatalf("candidate = %q, %d, %v", id, generation, err)
	}
	if _, _, err := krasisAPTCandidate(append(events, packageEvent{ID: "krasis-workspace;0.9.4~preview.g583-1;amd64;" + krasisAPTOrigin}), 581); err == nil {
		t.Fatal("ambiguous preview candidate accepted")
	}
	if id, _, err := krasisAPTCandidate(events, 583); err != nil || id != "" {
		t.Fatalf("unexpected update at g583: %q %v", id, err)
	}
	const packageRevision = "krasis-workspace;0.9.4~preview.g582-2;amd64;" + krasisAPTOrigin
	if id, generation, err := krasisAPTCandidate([]packageEvent{{ID: packageRevision}}, 582); err != nil || id != packageRevision || generation != 582 {
		t.Fatalf("same-generation Debian revision: %q, %d, %v", id, generation, err)
	}
}

func TestPackageKitSimulationAllowsOnlyOneProductUpgrade(t *testing.T) {
	const next = "krasis-workspace;0.9.4~preview.g582-1;amd64;" + krasisAPTOrigin
	expected := []packageEvent{{Info: pkUpdating, ID: next}}
	if !krasisOnlyUpgrade(expected, next) {
		t.Fatal("single product upgrade denied")
	}
	if krasisOnlyUpgrade(nil, next) {
		t.Fatal("no-op simulation accepted")
	}
	for _, info := range []uint32{pkUpdating, 12, 13, 14, 15, 19, 20} {
		if krasisOnlyUpgrade(append(expected, packageEvent{Info: info, ID: "unrelated"}), next) {
			t.Fatalf("second action %d accepted", info)
		}
	}
}

type packageKitTransactionStub struct {
	dbus.BusObject
	call func(context.Context, string) error
}

func (s packageKitTransactionStub) CallWithContext(ctx context.Context, method string, _ dbus.Flags, _ ...any) *dbus.Call {
	return &dbus.Call{Err: s.call(ctx, method)}
}

func (packageKitTransactionStub) Destination() string   { return ":1.1" }
func (packageKitTransactionStub) Path() dbus.ObjectPath { return "/org/freedesktop/PackageKit/test" }

func TestPackageKitCancelsWhenStartReplyIsInterrupted(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	cancelCalls := 0
	transaction := packageKitTransactionStub{call: func(callCtx context.Context, method string) error {
		switch method {
		case packageTransaction + ".UpdatePackages":
			stop()
			return callCtx.Err()
		case packageTransaction + ".Cancel":
			cancelCalls++
			if callCtx.Err() != nil {
				t.Fatalf("cleanup uses a canceled context: %v", callCtx.Err())
			}
			if _, bounded := callCtx.Deadline(); !bounded {
				t.Fatal("cleanup has no deadline")
			}
			return errors.New("cleanup reply unavailable")
		default:
			t.Fatalf("unexpected method %q", method)
			return nil
		}
	}}
	if _, err := runPackageKitTransaction(ctx, transaction, nil, "UpdatePackages", pkOnlyTrusted, []string{"fixture"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("start error = %v, want context cancellation", err)
	}
	if cancelCalls != 1 {
		t.Fatalf("sent %d cleanup requests, want one", cancelCalls)
	}
}

func TestPackageKitDoesNotCancelFinishedTransaction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		exit   uint32
		failed bool
	}{
		{"completed", 1, false},
		{"failed", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transaction := packageKitTransactionStub{call: func(_ context.Context, method string) error {
				if method != packageTransaction+".UpdatePackages" {
					t.Fatalf("unexpected method %q", method)
				}
				return nil
			}}
			signals := make(chan *dbus.Signal, 1)
			signals <- &dbus.Signal{
				Sender: transaction.Destination(), Path: transaction.Path(),
				Name: packageTransaction + ".Finished", Body: []any{tc.exit, uint32(0)},
			}
			_, err := runPackageKitTransaction(t.Context(), transaction, signals, "UpdatePackages", pkOnlyTrusted, []string{"fixture"})
			if (tc.failed && !errors.Is(err, errPackageTransaction)) || (!tc.failed && err != nil) {
				t.Fatalf("unexpected result for Finished(%d): %v", tc.exit, err)
			}
		})
	}
}

func TestPackageKitApprovalFollowsOnlyTransactionStatus(t *testing.T) {
	tx := packageKitTransactionStub{call: func(context.Context, string) error { return nil }}
	signals := make(chan *dbus.Signal, 4)
	for _, sender := range []string{":1.2", tx.Destination()} {
		signals <- &dbus.Signal{Sender: sender, Path: tx.Path(), Name: "org.freedesktop.DBus.Properties.PropertiesChanged", Body: []any{packageTransaction, map[string]dbus.Variant{"Status": dbus.MakeVariant(uint32(31))}, []string{}}}
	}
	signals <- &dbus.Signal{Sender: tx.Destination(), Path: tx.Path(), Name: packageTransaction + ".Finished", Body: []any{uint32(1), uint32(2)}}
	close(signals)
	var events []bool
	_, err := runObservedPackageKitTransaction(t.Context(), tx, signals, "RefreshCache", func(wait bool) { events = append(events, wait) }, true)
	if err != nil || len(events) != 2 || !events[0] || events[1] {
		t.Fatalf("approval %v, err %v", events, err)
	}
}

func TestPreviewPackageVersionContract(t *testing.T) {
	read := func(file string) string {
		raw, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	var pkg struct{ Version string }
	if err := json.Unmarshal([]byte(read("frontend/package.json")), &pkg); err != nil || pkg.Version == "" {
		t.Fatal(err)
	}
	prefix := pkg.Version + "~preview.g"
	if packageGeneration(prefix+"701-1") != 701 || packageGeneration(prefix+"701-0") != 0 || packageGeneration("1.0.0~preview.g634-1") != 0 {
		t.Fatal("APT parser does not match the reviewed preview series")
	}
	for _, file := range []string{"scripts/build-linux-deb.sh", "scripts/publish-ubuntu-preview.sh"} {
		if !strings.Contains(read(file), "preview_base=$(sh scripts/preview-base.sh)") || !strings.Contains(read(file), "${preview_base}~preview.g$generation-$revision") || !strings.Contains(read("scripts/preview-base.sh"), pkg.Version) {
			t.Fatal("version drift", file)
		}
	}
}

func TestMajorBridgeVersion(t *testing.T) {
	for minor := '0'; minor <= '9'; minor++ {
		base := "2." + string(minor) + ".0~preview.g"
		if packageGeneration(base+"701-1") != 701 || packageGeneration(base+"678-1") != 0 {
			t.Fatal(base)
		}
	}
	for s, want := range map[string]int{
		"2.0.1~preview.g701-1": 0, "2.10.0~preview.g701-1": 0, "3.0.0~preview.g701-1": 0,
		"1.1.0~preview.g701-1": 701, "1.2.0~preview.g701-1": 701, "1.3.0~preview.g701-1": 701, "1.4.0~preview.g701-1": 701,
		"1.4.0~preview.g678-1": 0, "1.5.0~preview.g701-1": 0, "1.0.0~preview.g701-1": 701, "0.9.4~preview.g678-1": 678, "1.0.1~preview.g701-1": 0, "1.0.0~preview.g0701-1": 0, "1.0.0~preview.g701-1x": 0} {
		if got := packageGeneration(s); got != want {
			t.Fatal(s, got)
		}
	}
}

func TestPreviewPolicy(t *testing.T) {
	data, err := os.ReadFile("../../scripts/preview-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]int
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for version, want := range cases {
		if got := packageGeneration(version); got != want {
			t.Errorf("%s: got %d, want %d", version, got, want)
		}
	}
}
