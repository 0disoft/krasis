package productcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

const (
	ExitOK               = 0
	ExitInternal         = 1
	ExitUsage            = 2
	ExitPolicyDenied     = 3
	ExitAgentUnavailable = 4
	ExitAuthentication   = 5
	ExitTransport        = 6
	ExitUnsafeState      = 7
)

type apiClient interface {
	Runtime(context.Context) (localapi.RuntimeInfo, error)
	Update(context.Context, localapi.UpdateRequest) (localapi.UpdateResult, error)
	SendDiagnostic(context.Context, string) (localapi.DiagnosticTransferResult, error)
	CollectDiagnostic(context.Context, localapi.DiagnosticCollectionRequest) (localapi.DiagnosticCollectionResult, error)
	Clipboard(context.Context, localapi.ClipboardRequest) (localapi.ClipboardResult, error)
	Status(context.Context) (localapi.Status, error)
	Diagnostics(context.Context) (localapi.Diagnostics, error)
	Trust(context.Context) (localapi.Trust, error)
	Topology(context.Context) (localapi.Topology, error)
	Connect(context.Context, string) (localapi.OperationResult, error)
	Disconnect(context.Context) (localapi.OperationResult, error)
	Pair(context.Context, localapi.OperationRequest) (localapi.OperationResult, error)
	RevokeTrust(context.Context, string) (localapi.OperationResult, error)
	SafeStop(context.Context) (localapi.OperationResult, error)
}

type dependencies struct {
	localAppData   string
	openClient     func(string) (apiClient, error)
	executable     string
	launch         func(string) error
	inspectHost    func(context.Context, string, string) doctorHost
	agentAvailable func() (bool, error)
}

type options struct {
	json       bool
	controlDir string
	args       []string
}

func Run(ctx context.Context, args []string, stdout, stderr io.Writer, localAppData string) int {
	return run(ctx, args, stdout, stderr, dependencies{
		localAppData: localAppData,
		inspectHost:  inspectDoctorHost,
		openClient: func(directory string) (apiClient, error) {
			return localapi.OpenClient(directory)
		},
	})
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, deps dependencies) int {
	parsed, err := parseGlobalOptions(args)
	if err != nil || len(parsed.args) == 0 {
		writeUsageError(stderr, err)
		return ExitUsage
	}
	if err := validateCommandArgs(parsed.args); err != nil {
		writeUsageError(stderr, err)
		return ExitUsage
	}
	if parsed.args[0] == "help" {
		if parsed.controlDir != "" {
			writeUsageError(stderr, usageError("help does not use --control-dir"))
			return ExitUsage
		}
		return writeOutput(stdout, stderr, commandHelp(), ExitOK, parsed.json)
	}
	if parsed.args[0] == "version" {
		var client apiClient
		if control, err := ResolveControlDirectory(deps.localAppData, parsed.controlDir); err == nil {
			client, _ = deps.openClient(control)
		}
		return writeOutput(stdout, stderr, version(ctx, client), ExitOK, parsed.json)
	}
	if parsed.args[0] == "relaunch" {
		if len(parsed.args) == 2 && deps.launch == nil {
			deps.launch = launchrecord.StartAtLogin
		}
		if parsed.controlDir != "" {
			writeUsageError(stderr, usageError("relaunch does not use --control-dir"))
			return ExitUsage
		}
		if runtime.GOOS == "windows" {
			if value, code, handled := relaunchUpdatedUI(ctx, deps, peerupdate.LaunchStagedUI); handled {
				return writeOutput(stdout, stderr, value, code, parsed.json)
			}
		}
		value, code := relaunch(deps)
		return writeOutput(stdout, stderr, value, code, parsed.json)
	}
	if parsed.args[0] == "app" && parsed.args[1] == "ensure" {
		if parsed.controlDir != "" {
			writeUsageError(stderr, usageError("app ensure does not use --control-dir"))
			return ExitUsage
		}
		value, code := ensureApp(ctx, deps)
		return writeOutput(stdout, stderr, value, code, parsed.json)
	}
	if parsed.args[0] == "app" && parsed.args[1] == "recovery-status" {
		if parsed.controlDir != "" {
			writeUsageError(stderr, usageError("app recovery-status does not use --control-dir"))
			return ExitUsage
		}
		value, code := recoveryStatus(deps.localAppData)
		return writeOutput(stdout, stderr, value, code, parsed.json)
	}
	if parsed.args[0] == "app" && parsed.args[1] == "repair" {
		if parsed.controlDir != "" {
			writeUsageError(stderr, usageError("app repair does not use --control-dir"))
			return ExitUsage
		}
		value, code := repairApp(deps)
		return writeOutput(stdout, stderr, value, code, parsed.json)
	}
	if parsed.args[0] == "doctor" {
		value, code := runDoctor(ctx, parsed, deps)
		return writeOutput(stdout, stderr, value, code, parsed.json)
	}
	if parsed.args[0] == "update" && parsed.args[1] == "verify" {
		executable := deps.executable
		if executable == "" {
			executable, _ = os.Executable()
		}
		executable, err = updateBundleExecutable(deps.localAppData, executable)
		if err != nil {
			return writeOutput(stdout, stderr, updateVerifyResult{SchemaVersion: updateVerifySchema, Code: "bundle_source_invalid"}, ExitUnsafeState, parsed.json)
		}
		value, code := verifyCurrentBundle(executable)
		return writeOutput(stdout, stderr, value, code, parsed.json)
	}
	if parsed.args[0] == "diagnostics" && len(parsed.args) == 2 && parsed.args[1] == "export" {
		if parsed.controlDir != "" {
			writeUsageError(stderr, usageError("diagnostics export does not use --control-dir"))
			return ExitUsage
		}
		value, code := exportDiagnostics(deps.localAppData)
		return writeOutput(stdout, stderr, value, code, parsed.json)
	}
	control, err := ResolveControlDirectory(deps.localAppData, parsed.controlDir)
	if err != nil {
		fmt.Fprintln(stderr, "config_error: invalid CLI configuration")
		return ExitUsage
	}
	client, err := deps.openClient(control)
	if err != nil {
		return writeClientError(stderr, err)
	}
	executable := deps.executable
	if executable == "" {
		executable, _ = os.Executable()
	}
	if parsed.args[0] == "update" && parsed.args[1] == "send" {
		executable, err = updateBundleExecutable(deps.localAppData, executable)
		if err != nil {
			return writeOutput(stdout, stderr, localapi.UpdateResult{Schema: localapi.UpdateSchema, Code: "bundle_source_invalid"}, ExitUnsafeState, parsed.json)
		}
	}
	value, code, err := dispatch(ctx, client, parsed.args, executable)
	if err != nil {
		return writeClientError(stderr, err)
	}
	return writeOutput(stdout, stderr, value, code, parsed.json)
}

func writeOutput(stdout, stderr io.Writer, value any, code int, jsonOutput bool) int {
	output := &checkedOutput{writer: stdout}
	if jsonOutput {
		if err := json.NewEncoder(output).Encode(value); err != nil {
			fmt.Fprintln(stderr, "internal_error: write output")
			return ExitInternal
		}
	} else {
		writeHuman(output, value)
	}
	if output.err != nil {
		fmt.Fprintln(stderr, "internal_error: write output")
		return ExitInternal
	}
	return code
}

type checkedOutput struct {
	writer io.Writer
	err    error
}

func (output *checkedOutput) Write(p []byte) (int, error) {
	if output.err != nil {
		return 0, output.err
	}
	n, err := output.writer.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	output.err = err
	return n, err
}

func dispatch(ctx context.Context, client apiClient, args []string, executable string) (any, int, error) {
	switch args[0] {
	case "app":
		if args[1] == "connect" || args[1] == "connect-status" {
			return connectPeerApp(ctx, client, args[1:])
		}
		return openPeerApp(ctx, client, args[1:])
	case "credential":
		return dispatchCredential(ctx, client, args[1:])
	case "migration":
		return dispatchMigration(ctx, client, args[1:])
	case "connection":
		return dispatchConnection(ctx, client, args[1:])
	case "doctor":
		return doctor(ctx, client)
	case "update":
		return dispatchUpdate(ctx, client, args[1:], executable)
	case "clipboard":
		return dispatchClipboard(ctx, client, args[1:])
	case "status":
		if len(args) != 1 {
			return nil, ExitUsage, usageError("status accepts no arguments")
		}
		value, err := client.Status(ctx)
		return value, ExitOK, err
	case "diagnostics":
		return dispatchDiagnostics(ctx, client, args[1:])
	case "topology":
		if len(args) != 1 {
			return nil, ExitUsage, usageError("topology accepts no arguments")
		}
		value, err := client.Topology(ctx)
		return value, ExitOK, err
	case "connect":
		if len(args) != 2 {
			return nil, ExitUsage, usageError("connect requires a peer alias")
		}
		return operation(client.Connect(ctx, args[1]))
	case "disconnect":
		if len(args) != 1 {
			return nil, ExitUsage, usageError("disconnect accepts no arguments")
		}
		return operation(client.Disconnect(ctx))
	case "safe-stop":
		if len(args) != 1 {
			return nil, ExitUsage, usageError("safe-stop accepts no arguments")
		}
		return operation(client.SafeStop(ctx))
	case "trust":
		return dispatchTrust(ctx, client, args[1:])
	case "pair":
		return dispatchPair(ctx, client, args[1:])
	default:
		return nil, ExitUsage, usageError("unknown command")
	}
}

func dispatchTrust(ctx context.Context, client apiClient, args []string) (any, int, error) {
	if len(args) == 1 && args[0] == "list" {
		value, err := client.Trust(ctx)
		return value, ExitOK, err
	}
	if len(args) == 2 && args[0] == "revoke" {
		return operation(client.RevokeTrust(ctx, args[1]))
	}
	return nil, ExitUsage, usageError("trust requires list or revoke FINGERPRINT")
}

func dispatchPair(ctx context.Context, client apiClient, args []string) (any, int, error) {
	switch {
	case len(args) == 6 && (args[0] == "listen" || args[0] == "dial") && validInboundOption(args[3]) && args[4] == "--replace":
		allow := args[3] == "--allow-inbound-control"
		return operation(client.Pair(ctx, localapi.OperationRequest{PairingAction: strings.ToUpper(args[0]), PeerAlias: args[1], Address: args[2], AllowInboundControl: &allow, Fingerprint: args[5]}))
	case len(args) == 4 && (args[0] == "listen" || args[0] == "dial") && validInboundOption(args[3]):
		allow := args[3] == "--allow-inbound-control"
		return operation(client.Pair(ctx, localapi.OperationRequest{PairingAction: strings.ToUpper(args[0]), PeerAlias: args[1], Address: args[2], AllowInboundControl: &allow}))
	case len(args) == 2 && args[0] == "status":
		return operation(client.Pair(ctx, localapi.OperationRequest{PairingAction: "STATUS", PairingID: args[1]}))
	case len(args) == 3 && args[0] == "begin" && args[2] == "--allow-inbound-control":
		allow := true
		return operation(client.Pair(ctx, localapi.OperationRequest{PairingAction: "BEGIN", PeerAlias: args[1], AllowInboundControl: &allow}))
	case len(args) == 3 && args[0] == "confirm":
		return operation(client.Pair(ctx, localapi.OperationRequest{PairingAction: "CONFIRM", PairingID: args[1], ConfirmationCode: args[2]}))
	case len(args) == 2 && args[0] == "cancel":
		return operation(client.Pair(ctx, localapi.OperationRequest{PairingAction: "CANCEL", PairingID: args[1]}))
	default:
		return nil, ExitUsage, usageError("pair requires listen, dial, status, confirm, or cancel arguments")
	}
}

func operation(value localapi.OperationResult, err error) (any, int, error) {
	if err != nil {
		return nil, ExitInternal, err
	}
	switch value.Status {
	case "COMPLETED":
		return value, ExitOK, nil
	case "REJECTED":
		if value.Code == "not_configured" {
			return value, ExitPolicyDenied, nil
		}
		return value, ExitUnsafeState, nil
	case "FAILED":
		return value, ExitUnsafeState, nil
	default:
		return nil, ExitTransport, localapi.ErrProtocol
	}
}

func (value usageError) Error() string { return string(value) }

func writeClientError(stderr io.Writer, err error) int {
	switch {
	case errors.As(err, new(usageError)):
		writeUsageError(stderr, err)
		return ExitUsage
	case errors.Is(err, localapi.ErrUnavailable):
		fmt.Fprintln(stderr, "agent_unavailable: start krasis-agent and retry")
		return ExitAgentUnavailable
	case errors.Is(err, localapi.ErrAuthentication):
		fmt.Fprintln(stderr, "authentication_error: local agent credentials are invalid")
		return ExitAuthentication
	case errors.Is(err, localapi.ErrTransport), errors.Is(err, localapi.ErrProtocol):
		fmt.Fprintln(stderr, "transport_error: incompatible local agent response")
		return ExitTransport
	default:
		fmt.Fprintln(stderr, "internal_error: command failed")
		return ExitInternal
	}
}

func writeUsageError(stderr io.Writer, err error) {
	if err != nil {
		fmt.Fprintln(stderr, "usage_error:", err)
	}
	fmt.Fprintln(stderr, "usage: krasis-cli [--json] [--control-dir DIR] help|version|doctor|update|clipboard|status|diagnostics|topology|migration|credential|connection|connect|disconnect|pair|trust|safe-stop")
}
