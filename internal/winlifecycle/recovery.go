//go:build windows || linux

package winlifecycle

import "context"

// RecoveryHints shortens the desktop's next status poll. Notifications
// cannot establish session readiness or grant input authority.
func RecoveryHints(parent context.Context) (<-chan struct{}, func()) {
	ctx, cancel := context.WithCancel(parent)
	hints := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchRecovery(ctx, func() {
			select {
			case hints <- struct{}{}:
			default:
			}
		})
	}()
	// Leave hints open on registration failure: the timer remains authoritative.
	return hints, func() { cancel(); <-done }
}
