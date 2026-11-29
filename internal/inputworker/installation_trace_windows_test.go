//go:build windows

package inputworker

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func captureInstallationTrace(events *[]string) installationTrace {
	return installationTrace{
		start: func(stage string) func(error) {
			return beginReadyTrace(func(event readyTraceEvent) {
				*events = append(*events, event.stage+" "+event.outcome)
			}, readyNativeInputPipe, stage, 0)
		},
		prefix: "native-installation",
	}
}

func TestNativeInstallationTraceIdentifiesFailedRootOpen(t *testing.T) {
	var events []string
	trace := captureInstallationTrace(&events)
	root := filepath.Join(t.TempDir(), "missing")
	installation, err := loadInstallationDirectoryMode(root, filepath.Join(root, "Input"), true, nil, trace)
	if installation != nil || !errors.Is(err, ErrAuthority) {
		t.Fatalf("missing installation returned (%v, %v)", installation, err)
	}
	want := []string{"native-installation-root-open begin", "native-installation-root-open failed"}
	if !slices.Equal(events, want) {
		t.Fatalf("trace = %v, want %v", events, want)
	}
}

func TestNativeInstallationTraceDistinguishesImageHandleQueries(t *testing.T) {
	var events []string
	trace := captureInstallationTrace(&events).at("input-image").at("match")
	installation := imagePinFixture(t)
	first, second := installation.images[0].file, installation.images[1].file
	if trace.samePinnedImage(first, second) {
		t.Fatal("traced check accepted a different file")
	}
	var want []string
	for _, handle := range []string{"inherited", "fixed"} {
		for _, query := range []string{"type", "info"} {
			stage := "native-installation-input-image-match-" + handle + "-" + query
			want = append(want, stage+" begin", stage+" ok")
		}
	}
	if !slices.Equal(events, want) {
		t.Fatalf("trace = %v, want %v", events, want)
	}
}
