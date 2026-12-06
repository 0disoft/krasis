package application

import "github.com/0disoft/krasis/internal/control"

// PauseIfLocal runs a session cancellation while holding the same gate that
// admits inbound and outbound leases. The caller must cancel the owning
// context synchronously. It must not call back into the runtime.
func (runtime *SessionRuntime) PauseIfLocal(cancel func()) bool {
	if cancel == nil || !runtime.mu.TryLock() {
		return false
	}
	defer runtime.mu.Unlock()
	if runtime.control.State != control.StateLocal || runtime.pressed.Count() != 0 {
		return false
	}
	cancel()
	return true
}
