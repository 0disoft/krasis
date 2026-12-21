package residentagent

import "github.com/0disoft/krasis/internal/peerupdate"

func (o *Operations) workspaceRuntime() peerupdate.WorkspaceRuntime {
	o.mu.Lock()
	defer o.mu.Unlock()
	mode := "IDLE"
	switch {
	case o.sessionOutcome != nil && o.sessionOutcome.dataOnly:
		// A serial transfer occupies the session slot without running input.
		mode = "IDLE"
	case o.sessionDone != nil && o.sessionState == "CONNECTED":
		mode = "LEGACY"
		if o.workspacePair || o.sessionOutcome != nil && o.sessionOutcome.nativeWorkspace {
			mode = "V1"
		}
	case o.workspacePair || o.sessionDone != nil || o.recoveryLoop != nil:
		mode = "TRANSITION"
	}
	return peerupdate.WorkspaceRuntime{Ring: workspaceRing(), Mode: mode}
}
