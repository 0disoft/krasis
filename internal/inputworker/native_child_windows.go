//go:build windows

package inputworker

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/0disoft/krasis/internal/crashguard"
	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/inputdesktop"
	"github.com/0disoft/krasis/internal/wininput"
	"golang.org/x/sys/windows"
)

const nativeBootstrapSize = bootstrapSize + 24

var nativeHandleInformation = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetHandleInformation")

// RunInstalledNativeWorker accepts only the fixed protected worker modes. The
// inherited service/agent pipe handles are identity proofs, never read/write
// transports here. Both authenticators run independently before native input.
func RunInstalledNativeWorker(ctx context.Context, releaseOnly bool) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrAuthority
	}
	if _, err := fixedInputProcessIdentity(true); err != nil {
		return err
	}
	var data [nativeBootstrapSize]byte
	if _, err := io.ReadFull(os.Stdin, data[:]); err != nil {
		return ErrAuthority
	}
	return runInstalledNativeInput(ctx, data, releaseOnly)
}

func runInstalledNativeInput(ctx context.Context, data [nativeBootstrapSize]byte, releaseOnly bool) (result error) {
	readyPipe := nativeReadyPipe(releaseOnly)
	endPrepare := traceReadyPhase(readyPipe, "native-prepare", 0)
	prepareStarted := time.Now()
	desktopReady := false
	defer func() {
		if !desktopReady {
			endPrepare(result)
		}
	}()
	handles, err := adoptNativeHandles(nativeBootstrapHandles(data))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handles[0])
	defer windows.CloseHandle(handles[2])
	defer windows.CloseHandle(handles[3])
	imageFile := os.NewFile(uintptr(handles[1]), "native-input-agent-image")
	defer func() {
		if imageFile != nil {
			_ = imageFile.Close()
		}
	}()
	imagePin := os.NewFile(uintptr(handles[4]), "native-input-service-image")
	defer imagePin.Close()

	// Match the live process that actually created this child before using
	// any borrowed image pin. Its fixed image and console token are checked
	// again below, while both independently opened file pins are still live.
	if !nativeLaunchParent(handles[3]) {
		return ErrAuthority
	}
	var nativeProfile handoff.StartupProfile
	if releaseOnly {
		nativeProfile.Native[1].PreInstallMicros = uint32(min(time.Since(prepareStarted), handoff.Window).Microseconds())
	}
	installTrace := nativeInstallationTrace(readyPipe)
	started := time.Now()
	endInstallation := installTrace.begin()
	installation, err := loadFixedInstallationWithPin(true, imagePin, installTrace)
	if err != nil {
		endInstallation(err)
		return err
	}
	defer installation.Close()
	endDigests := installTrace.at("digests").begin()
	agentDigest, serviceDigest, err := installation.workerDigests()
	endDigests(err)
	endInstallation(err)
	if err != nil {
		return err
	}
	nativeProfile.Record(handoff.WorkerInstalledValidation, time.Since(started))
	nativeProfile.RecordLoad(installation.loadElapsed)
	var packet [bootstrapSize]byte
	copy(packet[:], data[:bootstrapSize])
	if _, _, err := decodeWorkerBootstrapHandles(packet, agentDigest); err != nil {
		return ErrAuthority
	}
	startup, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	started = time.Now()
	proof, err := authenticateServiceInstalled(startup, uintptr(handles[2]), serviceDigest, installation)
	if err != nil {
		return err
	}
	defer proof.Close()
	var recoveryService windows.Handle
	if releaseOnly {
		recoveryService, err = pinNativeRecoveryService(handles[2], proof)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(recoveryService)
	}
	if installation.adoptWorkerAgentImage(proof, imageFile) != nil {
		return ErrAuthority
	}
	nativeProfile.Record(handoff.WorkerServiceAuth, time.Since(started))
	imageFile = nil
	started = time.Now()
	authority, err := authenticateAgentInstalled(uintptr(handles[0]), agentDigest, installation)
	if err != nil {
		return err
	}
	nativeProfile.Record(handoff.WorkerAgentAuth, time.Since(started))
	defer authority.Close()
	started = time.Now()
	if !validNativeParent(handles[3], installation, serviceDigest) {
		return ErrAuthority
	}
	nativeProfile.Record(handoff.WorkerIdentity, time.Since(started))
	var leaseData [leaseSize]byte
	copy(leaseData[:], packet[bootstrapLeaseOffset:])
	lease, err := decodeLease(leaseData, time.Now())
	if err != nil || lease.Capture || lease.Presentation || startup.Err() != nil || wininput.InitializePhysicalCoordinates() != nil {
		return ErrAuthority
	}
	// Full installed service/agent/parent/lease validation precedes scheduling.
	// Both the input and release-only child retain the scope through joined
	// proof-owner cleanup; no authority or deadline is changed by promotion.
	restoreScheduling := leaseWorkerProcessSchedulingScope()
	defer restoreScheduling()
	serviceCheck := func() error { return proof.check(false) }
	if releaseOnly {
		serviceCheck = func() error { return checkNativeRecoveryService(recoveryService, proof) }
	}
	proofWorker := newNativeProofWorker(ctx, serviceCheck)
	defer proofWorker.close() // Join before the deferred authority/handle cleanup.
	started = time.Now()
	return inputdesktop.RunInteractive(ctx, func() error { return authority.check(releaseOnly) }, func(scope *inputdesktop.Scope) error {
		desktopReady = true
		endPrepare(nil)
		nativeProfile.Record(handoff.WorkerDesktopReady, time.Since(started))
		endWrite := traceReadyPhase(readyPipe, "native-ready-write", 0)
		err := writeStartupReady(os.Stdout, nativeProfile)
		endWrite(err)
		if err != nil {
			return err
		}
		timing := &workerTiming{}
		execute := nativeInputExecutorWithProof(scope.Do, serviceCheck, func() bool { return nativeParentAlive(handles[3]) }, lease.ExpiresAt, releaseOnly, proofWorker.start, timing)
		if releaseOnly {
			// Guard-side commands have no native release capability. Only the
			// release-only framed handler executes within fresh authority/scope.
			_, err := crashguard.ServeWithInput(os.Stdin, os.Stdout, deniedGuardRelease{}, PortableReleaseHandler(wininput.NewInjectionPort(), execute))
			return err
		}
		// The parent worker owns the authoritative journal. This child's guard
		// journal stays empty; retirement must precede the parent's key-up.
		// Stay on the authenticated desktop owner. Raise its relative priority
		// once for the command loop, including pipe wakeups and SendInput
		// completion, without scheduling a new goroutine for each move.
		input := wininput.NewInstalledMotionPort(scope)
		wininput.RunSourceInputTask(func() {
			_, err = crashguard.ServeWithInput(os.Stdin, os.Stdout, input, portableInputHandler(input, execute, false, timing))
		})
		return err
	})
}

// Pin the exact fully authenticated service before input admission. Cleanup
// tolerates SCM StopPending, but never another/reused service process or pipe.
func pinNativeRecoveryService(pipe windows.Handle, proof *Authority) (windows.Handle, error) {
	if proof == nil || proof.kind != authorityService {
		return 0, ErrAuthority
	}
	var pid uint32
	if windows.GetNamedPipeServerProcessId(pipe, &pid) != nil {
		return 0, ErrAuthority
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return 0, ErrAuthority
	}
	// No recovery capability is published until the exact process has been
	// pinned AND a fresh pipe/SCM check succeeds. An initial SCM query would
	// repeat that RPC without detecting exits that this final check misses.
	if !nativeParentAlive(handle) || proof.check(false) != nil {
		_ = windows.CloseHandle(handle)
		return 0, ErrAuthority
	}
	return handle, nil
}

func checkNativeRecoveryService(handle windows.Handle, proof *Authority) error {
	if proof == nil || proof.kind != authorityService || !nativeParentAlive(handle) || proof.checkHeartbeat() != nil {
		return ErrAuthority
	}
	return nil
}

func adoptNativeHandles(values []uint64) ([]windows.Handle, error) {
	return adoptNativeReferences(values, 5)
}

func nativeBootstrapHandles(data [nativeBootstrapSize]byte) []uint64 {
	return []uint64{
		binary.BigEndian.Uint64(data[8:16]),
		binary.BigEndian.Uint64(data[16:24]),
		binary.BigEndian.Uint64(data[bootstrapSize : bootstrapSize+8]),
		binary.BigEndian.Uint64(data[bootstrapSize+8 : bootstrapSize+16]),
		binary.BigEndian.Uint64(data[bootstrapSize+16:]),
	}
}

func putNativeBootstrapHandles(data []byte, values [5]uint64) {
	binary.BigEndian.PutUint64(data[8:16], values[0])
	binary.BigEndian.PutUint64(data[16:24], values[1])
	for i, value := range values[2:] {
		binary.BigEndian.PutUint64(data[bootstrapSize+i*8:], value)
	}
}

func adoptNativeReferences(values []uint64, expected int) ([]windows.Handle, error) {
	if len(values) != expected {
		return nil, ErrAuthority
	}
	handles := make([]windows.Handle, 0, len(values))
	for _, value := range values {
		if value == 0 || uint64(uintptr(value)) != value {
			return nil, ErrAuthority
		}
		handle := windows.Handle(value)
		for _, prior := range handles {
			if prior == handle {
				return nil, ErrAuthority
			}
		}
		var flags uint32
		ok, _, _ := nativeHandleInformation.Call(uintptr(handle), uintptr(unsafe.Pointer(&flags)))
		if ok == 0 || flags&windows.HANDLE_FLAG_INHERIT == 0 {
			return nil, ErrAuthority
		}
		handles = append(handles, handle)
	}
	for _, handle := range handles {
		if windows.SetHandleInformation(handle, windows.HANDLE_FLAG_INHERIT, 0) != nil {
			for _, owned := range handles {
				_ = windows.CloseHandle(owned)
			}
			return nil, ErrAuthority
		}
	}
	return handles, nil
}

func nativeParentAlive(handle windows.Handle) bool {
	state, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT)
}

func nativeLaunchParent(handle windows.Handle) bool {
	pid, err := windows.GetProcessId(handle)
	return err == nil && pid != 0 && int(pid) == os.Getppid() && nativeParentAlive(handle)
}

func validNativeParent(handle windows.Handle, installation *Installation, digest [32]byte) bool {
	pid, err := windows.GetProcessId(handle)
	if err != nil || pid == windows.GetCurrentProcessId() || !nativeParentAlive(handle) {
		return false
	}
	var token windows.Token
	if windows.OpenProcessToken(handle, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	if !validConsoleToken(token, windows.WTSGetActiveConsoleSessionId()) {
		return false
	}
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return false
	}
	path := filepath.Join(root, "Krasis", "Input", "krasis-input.exe")
	var image [32768]uint16
	size := uint32(len(image))
	if windows.QueryFullProcessImageName(handle, 0, &image[0], &size) != nil || size == 0 || size >= uint32(len(image)) || !strings.EqualFold(path, windows.UTF16ToString(image[:size])) {
		return false
	}
	pin, err := pinIdentityImage(installation, path, digest)
	if err != nil {
		return false
	}
	return pin.Close() == nil
}

func startIsolatedInput(ctx context.Context, control *pipeConn, channel, service *Channel, lease Lease, installation *Installation, profile *handoff.StartupProfile, prepared ...*preparedNativePair) (*isolatedInput, error) {
	agentDigest, serviceDigest, err := installation.digests()
	if err != nil || ctx == nil || control == nil || lease.Capture || lease.Presentation {
		return nil, ErrAuthority
	}
	startup, cancel := nativePairStartup(ctx, lease.ExpiresAt)
	defer cancel()
	if err := authorizeWorkerOwners(startup, channel, service); err != nil {
		return nil, err
	}
	if !fixedInstalledInputProcess(serviceDigest, true, installation) {
		return nil, ErrAuthority
	}
	agentPipe, ok := channel.stream.(*pipeConn)
	if !ok {
		return nil, ErrAuthority
	}
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return nil, ErrAuthority
	}
	image, err := pinIdentityImage(installation, filepath.Join(root, "Krasis", "Input", "krasis-agent.exe"), agentDigest)
	if err != nil {
		return nil, err
	}
	defer image.Close()
	serviceImage, err := pinIdentityImage(installation, filepath.Join(root, "Krasis", "Input", "krasis-input.exe"), serviceDigest)
	if err != nil {
		return nil, err
	}
	defer serviceImage.Close()
	var handles []windows.Handle
	defer func() {
		for _, handle := range handles {
			_ = windows.CloseHandle(handle)
		}
	}()
	for _, source := range []windows.Handle{agentPipe.handle, windows.Handle(image.Fd()), control.handle, windows.CurrentProcess(), windows.Handle(serviceImage.Fd())} {
		var handle windows.Handle
		access, flags := uint32(0), uint32(windows.DUPLICATE_SAME_ACCESS)
		if source == windows.CurrentProcess() {
			access, flags = windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, 0
		}
		if windows.DuplicateHandle(windows.CurrentProcess(), source, windows.CurrentProcess(), &handle, access, true, flags) != nil {
			return nil, ErrAuthority
		}
		handles = append(handles, handle)
	}
	leaseData, err := encodeLease(lease, time.Now())
	if err != nil {
		return nil, err
	}
	packet, err := encodeWorkerBootstrap(uint64(handles[0]), uint64(handles[1]), agentDigest, leaseData)
	if err != nil {
		return nil, err
	}
	var data [nativeBootstrapSize]byte
	copy(data[:], packet[:])
	var values [5]uint64
	for i, handle := range handles {
		values[i] = uint64(handle)
	}
	putNativeBootstrapHandles(data[:], values)
	return startNativePair(startup, func(run context.Context, release bool) (*isolatedInput, error) {
		if len(prepared) == 1 && prepared[0] != nil {
			return prepared[0].bind(run, release, handles, data[:])
		}
		mode := "--native-input-worker"
		if release {
			mode = "--native-release-worker"
		}
		return startNativeChildClient(run, mode, handles, data[:])
	}, profile)
}

// Framing/retirement is shared; the two callers retain distinct authenticators
// and immutable desktop policies. No caller-selected command is admitted.
func startNativeChildClient(ctx context.Context, mode string, handles []windows.Handle, data []byte) (*isolatedInput, error) {
	if ctx == nil || ctx.Err() != nil || (mode != "--native-input-worker" && mode != "--native-login-worker" && mode != "--native-release-worker" && mode != "--native-login-release-worker") {
		return nil, ErrAuthority
	}
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return nil, ErrAuthority
	}
	command := exec.Command(filepath.Join(root, "Krasis", "Input", "krasis-input.exe"), mode)
	command.Dir = filepath.Dir(command.Path)
	command.Env = []string{} // No inherited PATH, profile, secrets or selectors.
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	for _, handle := range handles {
		command.SysProcAttr.AdditionalInheritedHandles = append(command.SysProcAttr.AdditionalInheritedHandles, syscall.Handle(handle))
	}
	process, err := crashguard.StartLocalInputCommandContext(ctx, command, data)
	if err != nil {
		var pending *crashguard.ExitPending
		if errors.As(err, &pending) {
			return nil, errors.Join(err, ErrRecovery)
		}
		return nil, err
	}
	var client *Client
	var nativeProfile handoff.NativeStartupProfile
	if mode == "--native-input-worker" || mode == "--native-release-worker" {
		client, nativeProfile, err = newNativePortableClient(ctx, process, mode == "--native-release-worker", uint32(command.Process.Pid))
	} else {
		client, err = newPortableClient(ctx, process)
	}
	if err != nil {
		closeErr := process.Close()
		var pending *crashguard.ExitPending
		if errors.As(closeErr, &pending) {
			return nil, errors.Join(err, closeErr, ErrRecovery)
		}
		return nil, errors.Join(err, closeErr)
	}
	input := newIsolatedInput(client, process, wininput.NewInjectionPort())
	input.nativeStartup = nativeProfile
	return input, nil
}
