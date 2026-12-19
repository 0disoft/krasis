//go:build desktop && windows

package workspacehost

import "testing"

func TestCheckOriginAndInstallIntentAreIndependent(t *testing.T) {
	for _, manual := range []bool{true, false} {
		s := &WorkspaceService{}
		s.release.wake = make(chan struct{}, 1)
		if manual {
			s.CheckRelease()
		} else {
			s.queueReleaseCheck(false)
		}
		// A duplicate tap cannot claim a check already queued by settings.
		s.CheckRelease()
		if !s.release.checkPending || s.release.manualCheck != manual || s.takeExplicitInstall() {
			t.Fatalf("incorrect check origin or install intent: manual=%v", manual)
		}
	}
}
