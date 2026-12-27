package residentagent

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/crashguard"
	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/lab"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/netobserve"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

// The preview supplies a dedicated authenticated source. Native hooks,
// permission prompts and protected desktop recovery remain product-owned.
type nativeWorkspaceSource interface {
	agent.ConnectionSource
	wrap(agent.SessionRunner) agent.SessionRunner
}
type nativeWorkspaceFactory func(*productConnection) (nativeWorkspaceSource, error)

type productConnection struct {
	profile  truststore.ConnectionProfile
	edge     control.ScreenEdge
	overlap  control.EdgeOverlap
	peer     transport.AuthenticatedPeerContext
	tls      *tls.Config
	deadline time.Time
	anchor   *x509.Certificate
	localKey string
}

func prepareProductConnection(identities *productidentity.Store, trust *truststore.Store, alias string, selected ...string) (productConnection, error) {
	return prepareProductConnectionMode(identities, trust, alias, false, selected...)
}

func prepareProductConnectionMode(identities *productidentity.Store, trust *truststore.Store, alias string, workspace bool, selected ...string) (productConnection, error) {
	var profile truststore.ConnectionProfile
	var record truststore.PeerRecord
	var extra string
	var err error
	var overlap control.EdgeOverlap
	if workspace {
		available := verticalLayoutSupported()
		profile, record, extra, overlap, err = trust.WorkspaceConnectionOverlap(alias, available)
		if err == nil && overlap.Enabled() && !available {
			err = control.ErrInvalidBoundaryConfig
		}
	} else {
		profile, record, err = trust.ConnectionWithPeer(alias)
	}
	if err != nil {
		return productConnection{}, err
	}
	if len(selected) > 0 && selected[0] != "" && profile.Fingerprint != selected[0] {
		return productConnection{}, errors.New("selected peer changed")
	}
	peer := transport.AuthenticatedPeerContext{CertificateSHA256: record.Fingerprint, Role: record.Role}
	leaf, err := trust.PeerKeyAnchor(peer, time.Now())
	if err != nil {
		return productConnection{}, err
	}
	role := transport.AuthenticatedPeerListener
	if peer.Role == transport.AuthenticatedPeerListener {
		role = transport.AuthenticatedPeerConnector
	}
	identity, err := identities.OpenTransportAnchor(role)
	if errors.Is(err, os.ErrNotExist) {
		identity, err = identities.OpenTransport(role, time.Now())
	}
	if err != nil {
		return productConnection{}, err
	}
	localKey, err := transport.ProductKeyFingerprint(identity.Leaf)
	if err != nil {
		return productConnection{}, err
	}
	local := func() (tls.Certificate, error) {
		current, err := identities.OpenTransportAnchor(role)
		if err != nil {
			return tls.Certificate{}, err
		}
		key, err := transport.ProductKeyFingerprint(current.Leaf)
		if err != nil || key != localKey {
			return tls.Certificate{}, errors.New("local paired key changed")
		}
		return productidentity.RenewableTransport(current, time.Now())
	}
	config, err := transport.NewProductKeyTLSConfig(local, leaf, role == transport.AuthenticatedPeerListener, func() error {
		current, err := trust.PeerKeyAnchor(peer, time.Now())
		if err != nil {
			return err
		}
		if !bytes.Equal(current.Raw, leaf.Raw) {
			return errors.New("paired key anchor changed")
		}
		return nil
	})
	if err != nil {
		return productConnection{}, err
	}
	transport.EnableCursorHeight(config)
	edge := control.ScreenEdge(profile.Edge)
	if extra != "" {
		edge = control.ScreenEdge(extra)
	}
	return productConnection{profile: profile, edge: edge, overlap: overlap, peer: peer, tls: config, anchor: leaf, localKey: localKey}, nil
}

func productRunner(identities *productidentity.Store, trust *truststore.Store, log *productlog.Logger, auxiliary ...func(context.Context, string, productConnection)) SessionRunner {
	return productRunnerWithTrace(identities, trust, log, nil, nil, nil, auxiliary...)
}

func productRunnerWithTrace(identities *productidentity.Store, trust *truststore.Store, log *productlog.Logger, captureTrace, sampleTrace func(), sampleGrantTrace func(time.Duration), auxiliary ...func(context.Context, string, productConnection)) SessionRunner {
	profiles := handoff.NewRolling(func(s handoff.Summary) {
		log.Handoff(s)
		// Summary emission follows return/cleanup, outside the active input
		// path. Capture slow network exchanges and local capture transitions.
		if sampleTrace != nil && handoffNeedsTrace(s) {
			sampleTrace()
		}
	})
	profiles.ObserveSlowServiceACK(sampleTrace)
	return func(parent context.Context, alias string, observer agent.SupervisorObserver) (err error) {
		prepared, err := prepareProductConnectionMode(identities, trust, alias, true, localapi.PeerFingerprint(parent))
		if err != nil {
			return err
		}
		fingerprint := prepared.peer.CertificateSHA256
		var permission func(bool)
		if reporter, ok := observer.(interface{ ObserveInputPermission(string, bool) }); ok {
			permission = func(waiting bool) { reporter.ObserveInputPermission(fingerprint, waiting) }
		}
		var native nativeWorkspaceSource
		var targets layoutPair
		var slot control.ScreenEdge
		if route, ok := observer.(*sessionObserver); ok {
			if route.native != nil {
				native, err = route.native(&prepared)
				if err != nil || native == nil {
					return errors.Join(err, ErrNotConfigured)
				}
				defer func() {
					if closeErr := native.Close(); closeErr != nil {
						err = errors.Join(err, closeErr)
					}
				}()
			} else {
				targets = route.alternatePeers(prepared)
			}
			if wininput.DualMonitorPreview && route.operations.localAppData != "" {
				slot, err = appsettings.MonitorSlot(route.operations.localAppData, prepared.edge)
				if err != nil {
					return err
				}
			}
		}
		var alt wininput.WaylandAlternate
		if len(targets) > 0 {
			alternate := targets[0]
			alt = wininput.WaylandAlternate{Edge: alternate.edge, Rearm: alternate.rearm, Band: alternate.overlap.Local}
		}
		route, _ := observer.(*sessionObserver)
		captureCtx := wininput.CapturePeer(parent, fingerprint, route != nil && route.automaticResume)
		pointer, err := wininput.OpenWaylandMonitor(captureCtx, prepared.edge, prepared.profile.Rearm(), prepared.overlap.Local, permission, alt, slot)
		if err != nil {
			return err
		}
		if native != nil && runtime.GOOS == "linux" && pointer == nil {
			x11, ok := native.(interface{ allowsX11() bool })
			if !ok || !x11.allowsX11() || wininput.IsWaylandSession() {
				return wininput.ErrUnsupportedInput
			}
		}
		if pointer != nil && len(targets) > 0 && !pointer.HasAlternate() {
			log.Event("alternate_boundary_unavailable")
			targets = nil
		}
		var receiver *wininput.WaylandReceiver
		if pointer != nil {
			allowed, err := trust.InboundControlAllowed(prepared.peer, time.Now())
			if err != nil {
				pointer.Close()
				return err
			}
			noteReceiver := func(code string) {
				if route != nil && route.automaticResume && route.operations != nil {
					_ = appsettings.UpdatePermission(route.operations.localAppData, localapi.AgentGeneration, false, true, code)
				}
			}
			if !allowed {
				noteReceiver("OFF")
			}
			if allowed {
				receiver, err = wininput.OpenWaylandReceiver(parent, pointer.Geometry(), prepared.profile.Rearm(), permission)
				if err == wininput.ErrWaylandPermissionExpired {
					noteReceiver("EXPIRED")
					pointer.Close()
					return err
				}
				if err != nil {
					noteReceiver("UNAVAILABLE")
					log.Event("wayland_inbound_unavailable")
					if native != nil || pointer.Geometry().Count == 2 {
						pointer.Close()
						return err
					}
				}
				if receiver != nil {
					noteReceiver("READY")
					defer receiver.Close()
				}
			}
		}
		var diagnostics lab.Diagnostics
		var geometry wininput.DisplayGeometry
		readGeometry := wininput.CurrentDisplayGeometry
		if pointer != nil {
			defer func() {
				cause := context.Cause(parent)
				if (cause == agent.ErrIdleMaintenance || cause == errMaintenancePause) && cancellationOnly(err, cause) && pointer.PauseForPackage(captureCtx) {
					return
				}
				pointer.Close()
			}()
			if native != nil && receiver == nil {
				return wininput.ErrUnsupportedInput
			}
			readGeometry = pointer.Geometry
			geometry = readGeometry()
			diagnostics.Display = lab.DisplayInfo{MonitorCount: geometry.Count, MouseButtons: 5}
		} else {
			diagnostics, err = wininput.NewPlatform().Diagnose(parent)
			if err != nil {
				return err
			}
			display := diagnostics.Display
			geometry = wininput.DisplayGeometry{Count: display.MonitorCount, Left: display.Left, Top: display.Top, Width: display.Width, Height: display.Height}
			if wininput.DualMonitorPreview && runtime.GOOS == "windows" && geometry.Count == 2 {
				readGeometry = func() wininput.DisplayGeometry { return wininput.MonitorGeometry(prepared.edge, slot) }
				geometry = readGeometry()
			}
		}
		if !geometry.Valid() {
			return errors.New("unsupported input display arrangement")
		}
		if native != nil && geometry.Count != 1 {
			return wininput.ErrUnsupportedInput
		}
		dualMonitor := geometry.Count == 2
		if dualMonitor {
			targets = nil
		}
		diagnostics.Display.Left, diagnostics.Display.Top = geometry.Left, geometry.Top
		diagnostics.Display.Width, diagnostics.Display.Height = geometry.Width, geometry.Height
		deadlineCtx, cancel := productConnectionContext(parent, prepared.deadline)
		defer cancel()
		ctx, cancelCause := context.WithCancelCause(deadlineCtx)
		defer cancelCause(context.Canceled)
		stopForGeometry := func() {
			log.Event("lifecycle_display_change")
			if wininput.DualMonitorPreview {
				cancelCause(&agentlifecycle.TransitionError{Event: agentlifecycle.EventDisplayChange})
			} else {
				cancelCause(wininput.ErrDisplayGeometryChanged)
			}
		}
		if pointer != nil {
			go func() {
				select {
				case <-pointer.Done():
					if pointer.DisplayChanged() {
						stopForGeometry()
					} else {
						cancelCause(errors.New("Wayland capture closed"))
					}
				case <-ctx.Done():
				}
			}()
		}
		network := netobserve.Start(ctx, func(code string) {
			log.Event(code)
			if session, ok := observer.(*sessionObserver); ok {
				session.observeLink(code)
			}
		}, log.WiFi)
		defer network.Close()
		if session, ok := observer.(*sessionObserver); ok {
			session.setNetworkRetry(network.RetryNow)
			defer session.setNetworkRetry(nil)
		}
		dialMonitor := netobserve.StartDial(ctx, log.Dial)
		defer dialMonitor.Close()
		worker := installedProductInput(prepared.deadline, cancelCause)
		if native != nil && runtime.GOOS == "windows" && worker == nil {
			return errPrivilegedInput
		}
		if worker != nil {
			worker.event = log.Event
			defer func() { err = errors.Join(err, worker.shutdown()) }()
			if dualMonitor {
				return errors.New("dual-monitor preview requires the portable Windows input backend")
			}
		}
		var input *wininput.InputAdapter
		var guard productSessionGuard
		defer func() {
			if guard != nil {
				closeErr := guard.Close()
				if closeErr != nil {
					log.Event("session_guard_close_failed")
				}
				err = errors.Join(err, closeErr)
			}
		}()
		if worker != nil {
			input, err = wininput.NewInputAdapterWithInjection(prepared.profile.Rearm(), diagnostics.Display.Width, worker)
			log.Event("installed_input_selected")
		} else if pointer != nil {
			if receiver == nil {
				input, err = wininput.NewInputAdapterWithReturnRearmDistance(prepared.profile.Rearm(), diagnostics.Display.Width)
			}
		} else {
			input, guard, err = portableProductInput(ctx, prepared.profile.Rearm(), diagnostics.Display.Width)
		}
		if err != nil {
			return err
		}
		input.SetReturnEdgeSpan(prepared.overlap.Local)
		if dualMonitor && pointer == nil {
			input.SetPreviewMonitor(geometry.MonitorRect())
		}
		if receiver != nil {
			receiver.SetReturnEdgeSpan(prepared.overlap.Local)
		}
		protectedActive := func(context.Context) (bool, error) { return false, nil }
		if reporter, ok := observer.(interface{ ObserveInputBackend(bool) }); ok {
			reporter.ObserveInputBackend(worker != nil)
		}
		if worker == nil {
			protectedActive = boundedProtectedInputInspection(observedProtectedInput(wininput.InspectProtectedInput, log.Event))
		}
		defer func() {
			if cause := context.Cause(ctx); errors.Is(cause, errProtectedInspectionUnavailable) {
				err = errors.Join(err, cause)
			}
			if failure := agent.DescribeSessionFailure(context.Cause(ctx)); failure.Component == "session-trust" {
				err = errors.Join(err, context.Cause(ctx))
			}
			if errors.Is(context.Cause(ctx), crashguard.ErrUnexpectedExit) {
				err = errors.Join(err, crashguard.ErrUnexpectedExit)
			}
			if errors.Is(context.Cause(ctx), wininput.ErrDisplayGeometryChanged) {
				err = errors.Join(err, wininput.ErrDisplayGeometryChanged)
			}
			if errors.Is(context.Cause(ctx), wininput.ErrProtectedInput) {
				err = errors.Join(err, wininput.ErrProtectedInput)
			}
			if errors.Is(context.Cause(ctx), errPrivilegedInput) {
				err = errors.Join(err, errPrivilegedInput)
			}
		}()
		for _, start := range auxiliary {
			start(ctx, alias, prepared)
		}
		sessionTLS := prepared.tls.Clone()
		if prepared.overlap.Enabled() || prepared.edge.Vertical() {
			listener := prepared.peer.Role == transport.AuthenticatedPeerConnector
			if prepared.overlap.Enabled() {
				if err := transport.EnableEdgeOverlap(sessionTLS, prepared.edge, prepared.overlap, listener); err != nil {
					return err
				}
			} else {
				transport.EnableVerticalLayout(sessionTLS, prepared.edge, listener)
			}
		}
		transport.EnableInputPressure(sessionTLS)
		if dualMonitor {
			transport.LimitDualMonitorPreview(sessionTLS, prepared.peer.Role == transport.AuthenticatedPeerConnector)
		}
		var source agent.ConnectionSource
		if native != nil {
			source = native
		} else {
			source, err = productNetworkSource(ctx, alias, prepared, sessionTLS, trust, log, observer, dialMonitor, network)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, source.Close()) }()
		}
		wrappedSource := &disconnectSource{ConnectionSource: source, intent: parent, log: log}
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		if guard == nil {
			guard, err = crashguard.StartProduct(executable)
			if err != nil {
				return err
			}
		}
		policy, err := trust.NewPeerPolicyMonitor(prepared.peer, time.Now())
		if err != nil {
			return err
		}
		monitorDone := make(chan struct{})
		go func() {
			defer close(monitorDone)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			monitorProductSessionObserved(ctx, ticker.C, guard.Done(), func(trace *truststore.ReadTrace) error {
				return policy.CheckAnchor(time.Now(), trace)
			}, cancel, func(code string) {
				log.Event(code)
				if cause := sessionTrustFailure(code); cause != nil {
					cancelCause(cause)
				}
				if code == "session_guard_exited" {
					cancelCause(crashguard.ErrUnexpectedExit)
				}
			}, func(snapshot truststore.ReadTraceSnapshot) {
				recordTrustTrace(snapshot, log.Event)
			})
		}()
		defer func() { cancel(); <-monitorDone }()
		var protectedOnce sync.Once
		stopProtected := func() {
			protectedOnce.Do(func() {
				log.Event("protected_input_detected")
				cancelCause(wininput.ErrProtectedInput)
			})
		}
		protectedDone := make(chan struct{})
		go func() {
			defer close(protectedDone)
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			if err := monitorProtectedInput(ctx, ticker.C, protectedActive, stopProtected); err != nil && ctx.Err() == nil {
				log.Event("protected_input_inspection_failed")
				cancelCause(err)
			}
		}()
		defer func() { cancel(); <-protectedDone }()
		config := agent.DefaultConfig(control.BoundaryConfig{Edge: prepared.edge, ScreenLeft: diagnostics.Display.Left, ScreenWidth: diagnostics.Display.Width, ScreenTop: diagnostics.Display.Top, ScreenHeight: diagnostics.Display.Height, RearmDistance: prepared.profile.Rearm(), AvoidCorners: true, EdgeSpan: prepared.overlap.Local})
		config.EdgeOverlap = prepared.overlap
		if route, ok := observer.(*sessionObserver); ok && route.operations.localAppData != "" {
			config.PointerPercent = appsettings.PointerPercent(route.operations.localAppData, prepared.peer.CertificateSHA256)
		}
		windowsPortable := runtime.GOOS == "windows" && worker == nil
		gesture := func(fp string) (string, error) {
			if route, ok := observer.(*sessionObserver); ok && route.operations.localAppData != "" {
				return appsettings.EdgeGesture(route.operations.localAppData, fp)
			}
			return "", nil
		}
		config.Boundary.Gesture, err = gesture(prepared.peer.CertificateSHA256)
		if err != nil {
			return err
		}
		if pointer != nil {
			if config.Boundary.Gesture == "double" {
				pointer.RequireDoublePush()
			}
			config.Boundary.Gesture = ""
		}
		if route, ok := observer.(*sessionObserver); ok && windowsPortable && !dualMonitor && route.edgeSwitch && config.Boundary.Gesture == "" {
			config.RearmOnStart = true
			config.BoundaryContinuation = route.gesture
		}
		for _, alternate := range targets {
			if !alternate.edge.Valid() {
				continue
			}
			boundary := config.Boundary
			boundary.Gesture, err = gesture(alternate.fingerprint)
			if err != nil {
				return err
			}
			if pointer != nil && boundary.Gesture == "hold" {
				boundary.Gesture = ""
			}
			boundary.Edge, boundary.RearmDistance, boundary.EdgeSpan = alternate.edge, alternate.rearm, alternate.overlap.Local
			var continuationConfig control.BoundaryConfig
			if windowsPortable && boundary.Gesture == "" {
				continuationConfig = boundary
			}
			if _, err := control.NewBoundaryDetector(boundary); err == nil {
				config.AlternateBoundaries = append(config.AlternateBoundaries, agent.AlternateBoundary{
					Config: boundary, Portal: pointer != nil, Continuous: windowsPortable && boundary.Gesture == "",
					Route: func(intent control.BoundaryIntent, pause func(func()) bool, interrupted func() bool) {
						observer.(*sessionObserver).routeBoundary(prepared, alternate, pause, continuationConfig, intent, interrupted)
					},
				})
			} else {
				log.Event("alternate_boundary_unavailable")
			}
		}
		physicalWidth, physicalHeight, awareness := uint32(diagnostics.Display.Width), uint32(diagnostics.Display.Height), int32(0)
		if pointer == nil {
			physicalWidth, physicalHeight, awareness = wininput.DisplayCoordinates()
		}
		boundary := &boundaryDiagnostics{summary: productlog.BoundarySummary{
			Left: diagnostics.Display.Left, Top: diagnostics.Display.Top, Width: diagnostics.Display.Width, Height: diagnostics.Display.Height,
			PhysicalWidth: physicalWidth, PhysicalHeight: physicalHeight, DPIAwareness: awareness,
			Edge: string(config.Boundary.Edge), Gap: config.Boundary.ActivationGap, Rearm: config.Boundary.RearmDistance,
		}}
		if dualMonitor {
			boundary.summary.MonitorPosition, boundary.summary.MonitorDPI = geometry.SelectedPosition()
			// Windows reports primary display dimensions even if another screen owns the edge.
			if pointer == nil {
				boundary.summary.PhysicalWidth, boundary.summary.PhysicalHeight = uint32(geometry.Width), uint32(geometry.Height)
			} else {
				// Portal zones describe logical units only.
				boundary.summary.PhysicalWidth, boundary.summary.PhysicalHeight = 0, 0
			}
		}
		log.Boundary(boundary.snapshot(false))
		defer func() { log.Boundary(boundary.snapshot(true)) }()
		config.SourceObserver = boundary
		if probe, ok := observer.(interface {
			observeMaintenanceLease(func() bool, func(func()) bool)
		}); ok {
			config.MaintenanceLease = probe.observeMaintenanceLease
		}
		if flow, ok := observer.(peer.ControlFlowObserver); ok {
			config.ControlObserver = flow
		}
		if sampleGrantTrace != nil {
			config.ControlObserver = grantTraceObserver{next: config.ControlObserver, sample: sampleGrantTrace}
		}
		config.HandoffProfiles = profiles
		progress := newRuntimeDiagnostics()
		if route != nil && route.operations != nil {
			progress.applied = &route.operations.appliedInputs
			progress.inputWait = &route.operations.inputWait
			pressure := &route.operations.heartbeatPressure
			pressure.Store(&progress.pressure)
			defer pressure.CompareAndSwap(&progress.pressure, nil)
		}
		progress.captureTrace = captureTrace
		progress.sampleTrace = sampleTrace
		config.CaptureRecovery = progress.pressure.recovering.Store
		config.LivenessObserver = progress
		config.QueueObserver = progress
		config.DestinationObserver = progress
		// Diagnostic sampling outlives cancellation until all session callbacks
		// have joined; only this runner's explicit defer stops its goroutine.
		progressCtx, stopProgress := context.WithCancel(context.WithoutCancel(ctx))
		progressDone := make(chan struct{})
		go func() { defer close(progressDone); progress.run(progressCtx, log) }()
		defer func() { stopProgress(); <-progressDone }()
		config.ActivationFailureObserver = func(err error) {
			failure := agent.DescribeSessionFailure(err)
			log.Event(productlog.ActivationCode(failure.Component, failure.Phase, failure.Code))
		}
		config.TerminationObserver = func(v agent.SessionTermination) {
			if v.Trigger {
				progress.observeTermination(v.ObservedAt, productlog.FaultCode(v.Failure.Component, v.Failure.Phase, v.Failure.Code), v.NetworkError, v.Canceled, log.ConnectionSnapshot())
			}
			log.SessionEnd(productlog.SessionEndSummary{ObservedAt: v.ObservedAt.Format(time.RFC3339Nano), Trigger: v.Trigger, Component: v.Component, Fault: productlog.FaultCode(v.Failure.Component, v.Failure.Phase, v.Failure.Code), Canceled: v.Canceled, Timeout: v.Timeout, Closed: v.Closed, NativeError: v.NativeError, NativeKnown: v.NativeKnown, NetworkError: v.NetworkError, NetworkPolicy: "unknown"})
		}
		// Initial conservative defaults, not a measured latency guarantee.
		config.Liveness = &agent.LivenessPolicy{HeartbeatInterval: productHeartbeatInterval, PeerTimeout: productPeerTimeout}
		backoff := agent.DefaultBackoffPolicy()
		backoff.Jitter = true
		checkGeometry := displayGeometryGuard(ctx, geometry, readGeometry, stopForGeometry)
		if wininput.DualMonitorPreview && runtime.GOOS == "windows" {
			defer startDisplayGeometryWatch(ctx, checkGeometry)()
		}
		hook := wininput.NewSourceHook(progress)
		if dualMonitor {
			if native, ok := any(hook).(interface{ SetPreviewMonitor(control.MonitorRect) }); ok {
				native.SetPreviewMonitor(geometry.MonitorRect())
			}
		}
		if x11, ok := any(hook).(interface {
			SetX11InputOrigin(*wininput.InputAdapter)
			X11LocalSamples() uint64
		}); ok && pointer == nil {
			x11.SetX11InputOrigin(input)
			if probe, ok := observer.(interface{ observeX11LocalSamples(func() uint64) }); ok {
				probe.observeX11LocalSamples(x11.X11LocalSamples)
			}
		}
		hook.SetPresentationReporter(log.Presentation)
		hook.SetAdmissionReporter(log.Event)
		hook.SetBoundaryGuard(checkGeometry)
		var sessionHook agent.SourceHook = hook
		if pointer != nil {
			sessionHook = pointer
		}
		if worker != nil {
			sessionHook = protectedSessionHook(hook, func(code string) {
				switch code {
				case "installed_source_refresh_joined":
					progress.pressure.recovering.Store(true)
				case "installed_source_capture_ready", "installed_source_capture_protected_ready", "installed_source_receive_only":
					progress.pressure.recovering.Store(false)
				}
				log.Event(code)
			})
			if capture, ok := sessionHook.(interface{ SetProtectedSource(agent.SourceHook) }); ok {
				capture.SetProtectedSource(worker.source)
			}
			worker.cursor.root = ctx
			if presenter, ok := sessionHook.(interface {
				SetProtectedReturnCursor(peer.ReturnCursorPresentation)
			}); ok {
				presenter.SetProtectedReturnCursor(worker)
			}
		}
		var inputGuard productInputGuard = guard
		if worker != nil || receiver != nil {
			inputGuard = workerOwnedPressGuard{}
		}
		var platformInput agent.InputBoundaryPort = input
		if receiver != nil {
			platformInput = receiver
			go func() {
				select {
				case <-receiver.Done():
					cancelCause(errors.New("Wayland remote input closed"))
				case <-ctx.Done():
				}
			}()
		}
		guarded := &guardedProductInput{InputBoundaryPort: platformInput, guard: inputGuard, log: log, geometry: checkGeometry, protected: protectedActive, stopProtected: stopProtected}
		var boundaryInput agent.InputBoundaryPort = guarded
		var authorizer peer.LeaseAuthorizer = productAuthorizer{policy}
		if pointer != nil && receiver == nil {
			authorizer = pointerSourceOnly{}
		}
		runSession := agent.RunSession
		if worker != nil {
			boundaryInput = &privilegedBoundary{guardedProductInput: guarded, worker: worker}
			authorizer = privilegedAuthorizer{LeaseAuthorizer: authorizer, input: worker}
			runSession = worker.sessionRunner(agent.RunSession, native != nil)
		}
		if receiver != nil {
			runSession = func(ctx context.Context, config agent.Config, dependencies agent.Dependencies) (agent.Result, error) {
				result, err := agent.RunSession(ctx, config, dependencies)
				if errors.Is(err, agent.ErrRecoveryUnverified) {
					return result, err
				}
				if resetErr := receiver.ResetAfterSession(); resetErr != nil {
					return result, errors.Join(agent.ErrRecoveryUnverified, err, resetErr)
				}
				return result, err
			}
		}
		if native != nil {
			runSession = native.wrap(runSession)
		}
		// The native pair owns a durable reservation after Next succeeds.
		// Check it before acquisition, never between reservation and wrap.
		validateInput := func() error {
			if err := checkGeometry(); err != nil {
				return err
			}
			if err := policy.CheckAnchor(time.Now(), nil); err != nil {
				return err
			}
			return ctx.Err()
		}
		if native != nil {
			wrappedSource.beforeAcquire = validateInput
		}
		wrappedSource.beforeReady = func() error {
			if native == nil {
				if err := validateInput(); err != nil {
					return err
				}
			}
			if reporter, ok := observer.(interface{ ObserveInputCapabilities(string, bool) }); ok {
				reporter.ObserveInputCapabilities(fingerprint, pointer == nil || receiver != nil)
			}
			if route != nil {
				route.prepareFeatures(fingerprint, string(prepared.edge))
			}
			return nil
		}
		supervisor := agent.SupervisorConfig{Session: config, Backoff: backoff, Now: time.Now, Wait: network.Wait, Observer: observer}
		if native == nil {
			supervisor.LinkDown = network.LinkDown
			supervisor.RecentRetry = progress.pressure.recentRetry
			if route != nil && route.operations.updates != nil {
				online, unsubscribe := route.operations.updates.WatchOnline(fingerprint)
				defer unsubscribe()
				supervisor.Wait = func(ctx context.Context, delay time.Duration) error {
					return network.WaitForPeer(ctx, delay, online)
				}
			}
		}
		return agent.RunSupervisor(ctx, supervisor, agent.SupervisorDependencies{
			Source: wrappedSource, Hook: sessionHook, Input: boundaryInput, Effects: agent.RuntimeEffects{}, Authorizer: authorizer, RunSession: runSession,
		})
	}
}

type productAuthorizer struct{ policy *truststore.PeerPolicyMonitor }

func (authorizer productAuthorizer) AuthorizeLease(ctx context.Context, peer transport.AuthenticatedPeerContext, session, epoch string, now time.Time) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	var trustTrace *truststore.ReadTrace
	if handoff.HasAttempt(ctx) {
		trustTrace = truststore.NewReadTrace()
	}
	allowed, err := authorizer.policy.InboundControlAllowedTraced(peer, now, trustTrace)
	if trustTrace != nil {
		handoff.RecordTrustRead(ctx, trustTrace.Snapshot().Durations)
	}
	if err != nil {
		return "", false, err
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if !allowed {
		return "", false, nil
	}
	// The current grant and exact paired identity were checked above; no
	// temporary single-entry grant map is needed to create a random lease ID.
	return (agent.AuthenticatedPeerAuthorizer{}).AuthorizeLease(ctx, peer, session, epoch, now)
}

// A captured physical Wayland mouse can control its paired peer and return.
type pointerSourceOnly struct{}

func (pointerSourceOnly) AuthorizeLease(context.Context, transport.AuthenticatedPeerContext, string, string, time.Time) (string, bool, error) {
	return "", false, nil
}
