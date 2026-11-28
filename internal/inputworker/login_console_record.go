package inputworker

import (
	"time"

	"github.com/0disoft/krasis/internal/logindiag"
)

type loginConsoleObservation struct {
	state   string
	failure *logindiag.RuntimeFailure
}

// Policy polls and input admission can observe the console concurrently.
// Publish only immutable diagnostics: fresh WTS results still decide admission.
// The existing policy recorder and final service record persist the snapshot;
// neither disk I/O nor its mutex may delay input admission.
func (r *loginRuntimeRecorder) observeConsole(state string, cause error) {
	var failure *logindiag.RuntimeFailure
	if cause != nil {
		detail := logindiag.New("prepare", 3, cause)
		failure = &logindiag.RuntimeFailure{Time: time.Now().UTC().Format(time.RFC3339Nano), Stage: "console", Win32Error: detail.Win32Error, Win32Known: detail.Win32Known}
	}
	next := &loginConsoleObservation{state: state}
	for {
		previous := r.console.Load()
		next.failure = failure
		if previous != nil {
			if previous.state == state && (failure == nil || previous.failure != nil &&
				previous.failure.Win32Error == failure.Win32Error && previous.failure.Win32Known == failure.Win32Known) {
				return
			}
			if failure == nil {
				next.failure = previous.failure
			}
		}
		if r.console.CompareAndSwap(previous, next) {
			return
		}
	}
}
