package residentagent

import "testing"

func TestWorkspaceRuntimeMode(t *testing.T) {
	o := &Operations{}
	check := func(mode string) {
		t.Helper()
		v := o.workspaceRuntime()
		if !v.Valid() || v.Mode != mode || v.Ring != workspaceRing() {
			t.Fatal(v)
		}
	}
	check("IDLE")
	o.sessionDone = make(chan struct{})
	o.sessionState = "CONNECTING"
	check("TRANSITION")
	o.sessionState = "CONNECTED"
	check("LEGACY")
	o.sessionOutcome = &sessionOutcome{nativeWorkspace: true}
	check("V1")
	o.sessionState = "DISCONNECTING"
	check("TRANSITION")
}
