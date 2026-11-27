//go:build windows

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/0disoft/krasis/internal/inputworker"
)

func main() {
	if len(os.Args) != 2 || !validInputMode(os.Args[1]) {
		fmt.Fprintln(os.Stderr, "invalid_input_mode")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "--native-input-worker", "--native-release-worker":
		err = inputworker.RunInstalledNativeWorker(context.Background(), os.Args[1] == "--native-release-worker")
	case "--prepared-input-worker":
		err = inputworker.RunInstalledPreparedWorker(context.Background())
	default:
		err = runInputMode(context.Background(), os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "input_worker_failed")
		os.Exit(1)
	}
}

func runInputMode(ctx context.Context, mode string) error {
	var installation *inputworker.Installation
	var err error
	if mode == "--service" || mode == "--login-worker" || mode == "--native-login-worker" || mode == "--native-login-release-worker" {
		installation, err = inputworker.LoadInstallation()
	} else {
		installation, err = inputworker.LoadWorkerInstallation()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "input_installation_unavailable")
		os.Exit(1)
	}
	defer installation.Close()
	switch mode {
	case "--service":
		return inputworker.RunService(installation)
	case "--login-worker":
		return inputworker.RunInstalledLoginConnection(ctx, installation)
	case "--native-login-worker":
		return inputworker.RunInstalledNativeLoginInput(ctx, installation)
	case "--native-login-release-worker":
		return inputworker.RunInstalledNativeLoginRelease(ctx, installation)
	default:
		return inputworker.RunInstalledWorker(ctx, installation)
	}
}

func validInputMode(mode string) bool {
	return mode == "--service" || mode == "--input-worker" || mode == "--prepared-input-worker" || mode == "--login-worker" || mode == "--native-input-worker" || mode == "--native-login-worker" || mode == "--native-release-worker" || mode == "--native-login-release-worker"
}
