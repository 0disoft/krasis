package inputworker

import (
	"context"
	"io"

	"github.com/0disoft/krasis/internal/handoff"
)

// The child emits one fixed diagnostic envelope only after independent native
// authentication and desktop entry. The ordinary fresh heartbeat still follows;
// both exchanges share its original budget and neither may inject input.
func newNativePortableClient(ctx context.Context, process portableTransport, releaseOnly bool, childPID uint32) (*Client, handoff.NativeStartupProfile, error) {
	run, cancel := context.WithTimeout(ctx, IdleTimeout)
	defer cancel()
	var profile *handoff.StartupProfile
	endRead := traceReadyPhase(nativeReadyPipe(releaseOnly), "worker-native-ready-read", childPID)
	err := process.ExchangeInput(run, func(_ io.Writer, reader io.Reader) error {
		var err error
		profile, err = readStartupReady(reader)
		return err
	})
	endRead(err)
	if err != nil {
		return nil, handoff.NativeStartupProfile{}, err
	}
	endHeartbeat := traceReadyPhase(nativeReadyPipe(releaseOnly), "worker-native-ready-heartbeat", childPID)
	client, err := newPortableClient(run, process)
	endHeartbeat(err)
	startup := handoff.NativeStartupFrom(profile)
	if !releaseOnly {
		startup.PreInstallMicros = 0
	}
	return client, startup, err
}
