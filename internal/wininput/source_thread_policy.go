package wininput

// Windows relative thread priorities. Keep policy independent of native calls.
const (
	sourceInputPriorityNormal      int32 = 0
	sourceInputPriorityAboveNormal int32 = 1
	sourceInputPriorityUnknown     int32 = 0x7fffffff
)

// A best-effort scheduling hint, never authority/readiness/retirement proof.
// Preserve an explicitly lower/higher priority and unknown/native failures.
func promoteSourceInputThread(get func() int32, set func(int32) bool) bool {
	if get() != sourceInputPriorityNormal {
		return false
	}
	return set(sourceInputPriorityAboveNormal)
}

// False means that we changed the thread but cannot prove restoration. That
// thread must remain locked rather than returning to unrelated Go work.
func sourceInputThreadPriorityScope(get func() int32, set func(int32) bool) func() bool {
	before := get()
	raised := promoteSourceInputThread(func() int32 { return before }, set)
	return func() bool { return !raised || set(before) }
}
