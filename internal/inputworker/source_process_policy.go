package inputworker

import "sync"

// Best-effort scheduling only: failures cannot grant authority or request
// service recovery. Preserve explicit priorities and later external changes.
// A failed restoration lasts only until this isolated one-lease child exits.
func scopedProcessPriority(normal, raised uint32, get func() uint32, set func(uint32) bool) func() {
	before := get()
	if before != normal || !set(raised) {
		return func() {}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			if get() == raised {
				set(before)
			}
		})
	}
}
