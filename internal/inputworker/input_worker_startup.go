package inputworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"runtime/trace"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/handoff"
)

// ErrStartupRetired is a rejection, never readiness or permission to inject.
// Only an authenticated service's complete, empty final report produces it.
var ErrStartupRetired = errors.New("input worker retired before readiness")

const (
	slowReadyWTSMicros               = 80_000
	slowReadyReleasePreInstallMicros = 40_000
)

// Keep READY details with the Go trace even when the handoff summary has no
// slot. The flight recorder bounds storage and saves slow grants independently.
func traceLeaseReady(ctx context.Context, elapsed time.Duration, profile *handoff.StartupProfile) {
	if !trace.IsEnabled() || profile == nil {
		return
	}
	data, err := json.Marshal(struct {
		UTC     time.Time               `json:"utc"`
		WaitUS  int64                   `json:"waitMicros"`
		Startup *handoff.StartupProfile `json:"startup"`
	}{time.Now().UTC(), elapsed.Microseconds(), profile})
	if err == nil {
		trace.Log(ctx, "krasis.input.lease_ready_detail", string(data))
	}
	sampleSlowReady(ctx, profile)
}

func sampleSlowReady(ctx context.Context, profile *handoff.StartupProfile) {
	emit := func(marker string) { traceReadyPhase(readyAgentPipe, marker, 0)(nil) }
	if profile.ServiceReadiness.Micros[handoff.ServiceLoginConsoleRead] >= slowReadyWTSMicros {
		handoff.SampleReady(ctx, handoff.ReadyWTS, emit)
	}
	if profile.Native[1].PreInstallMicros >= slowReadyReleasePreInstallMicros {
		handoff.SampleReady(ctx, handoff.ReadyReleasePreInstall, emit)
	}
}

func readInputWorkerStartup(reader io.Reader) (*handoff.StartupProfile, Report, bool, error) {
	return readInputWorkerStartupTraced(reader, nil)
}

type readyReadTrace func(string) func(error)

func (start readyReadTrace) begin(stage string) func(error) {
	if start == nil {
		return func(error) {}
	}
	return start(stage)
}

func readInputWorkerStartupTraced(reader io.Reader, start readyReadTrace) (*handoff.StartupProfile, Report, bool, error) {
	var prefix [8]byte
	endHeader := start.begin("agent-ready-header-read")
	_, err := io.ReadFull(reader, prefix[:])
	endHeader(err)
	if err != nil {
		_, err = receipt(Report{}, errors.Join(ErrProtocol, err))
		return nil, Report{}, false, err
	}
	if string(prefix[:4]) != "KRR1" {
		profile, err := readStartupReadyBody(reader, prefix, start)
		return profile, Report{}, false, err
	}
	endReport := start.begin("agent-ready-retirement-read")
	reader = io.MultiReader(bytes.NewReader(prefix[:]), reader)
	report, err := readReport(reader)
	report, err = receipt(report, err)
	if report.Source != nil || report.Completed != 0 || report.Recovery != (application.ReleaseReport{}) {
		err = errors.Join(err, ErrProtocol, ErrRecovery)
	}
	endReport(err)
	return nil, report, true, err
}

func readInputLeaseReady(reader io.Reader) (*handoff.StartupProfile, error) {
	return readInputLeaseReadyTraced(reader, nil)
}

func readInputLeaseReadyTraced(reader io.Reader, start readyReadTrace) (*handoff.StartupProfile, error) {
	profile, _, finished, err := readInputWorkerStartupTraced(reader, start)
	if finished && !errors.Is(err, ErrRecovery) && !errors.Is(err, ErrProtocol) {
		return nil, errors.Join(ErrStartupRetired, err)
	}
	return profile, err
}

// This report grants no authority. The service calls it only after the exact
// child has reported empty recovery AND its owned job/process has been joined.
func publishInputStartupRetired(ctx context.Context, stream startupPublisher, report Report, result error) error {
	if ctx == nil || ctx.Err() != nil || report.Source != nil || report.Completed != 0 ||
		report.Recovery != (application.ReleaseReport{}) || errors.Is(result, ErrRecovery) || errors.Is(result, ErrProtocol) {
		return ErrAuthority
	}
	deadline := time.Now().Add(time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(deadline) {
		deadline = limit
	}
	if err := stream.SetWriteDeadline(deadline); err != nil {
		return err
	}
	return writeReport(stream, report, result)
}
