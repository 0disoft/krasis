//go:build windows

package inputworker

import (
	"sync"

	"github.com/Microsoft/go-winio/pkg/etw"
	"github.com/Microsoft/go-winio/pkg/guid"
	"golang.org/x/sys/windows"
)

const readyTraceKeyword = 1

// The provider lives with the process so a controller can start recording
// after the service and its spare workers are already running.
var readyTraceProvider = sync.OnceValue(func() *etw.Provider {
	id := guid.GUID(windows.GUID{Data1: 0x8a43b4ca, Data2: 0x524e, Data3: 0x42e9, Data4: [8]byte{0xbe, 0xc8, 0x97, 0xc7, 0x36, 0xf8, 0xc0, 0xdd}})
	provider, _ := etw.NewProviderWithID("Krasis.InputReady", id, nil)
	return provider
})

var readyTraceOptions = []etw.EventOpt{etw.WithLevel(etw.LevelInfo), etw.WithKeyword(readyTraceKeyword)}

func enabledReadyTraceProvider() *etw.Provider {
	provider := readyTraceProvider()
	if provider == nil || !provider.IsEnabledForLevelAndKeywords(etw.LevelInfo, readyTraceKeyword) {
		return nil
	}
	return provider
}

func traceReadyPhase(pipe, stage string, peerPID uint32) func(error) {
	provider := enabledReadyTraceProvider()
	if provider == nil {
		return beginReadyTrace(nil, pipe, stage, peerPID)
	}
	return beginReadyTrace(func(event readyTraceEvent) {
		// ETW adds the emitting PID/TID and timestamp. Data fields contain
		// only fixed labels, elapsed time and the observed local peer PID.
		_ = provider.WriteEvent("ReadyPhase", readyTraceOptions, []etw.FieldOpt{
			etw.StringField("Pipe", event.pipe),
			etw.StringField("Stage", event.stage),
			etw.StringField("Outcome", event.outcome),
			etw.Uint32Field("PeerPID", event.peerPID),
			etw.Uint64Field("ElapsedMicros", uint64(event.elapsed.Microseconds())),
		})
	}, pipe, stage, peerPID)
}
