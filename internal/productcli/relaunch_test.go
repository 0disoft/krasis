package productcli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/localapi"
)

func TestRelaunchDoesNotNeedAgentOrAllowPathArguments(t *testing.T) {
	base, bundle := t.TempDir(), t.TempDir()
	self := filepath.Join(bundle, "krasis.exe")
	if err := os.WriteFile(self, []byte("MZ-test"), 0600); err != nil {
		t.Fatal(err)
	}
	count := 0
	deps := dependencies{localAppData: base, executable: filepath.Join(bundle, "krasis-cli.exe"),
		openClient: func(string) (apiClient, error) { t.Fatal("opened agent"); return nil, localapi.ErrUnavailable },
		launch: func(path string) error {
			if path != self {
				t.Fatal("wrong path")
			}
			count++
			return nil
		},
	}
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"relaunch", "--json"}, &out, &errOut, deps); code != ExitOK || !strings.Contains(out.String(), "launch_requested") || count != 1 {
		t.Fatalf("code=%d out=%s", code, out.String())
	}
	for _, args := range [][]string{{"relaunch", "other.exe"}, {"relaunch", "--control-dir", base}} {
		if code := run(context.Background(), args, &out, &errOut, deps); code != ExitUsage || count != 1 {
			t.Fatalf("unexpected launch: %v", args)
		}
	}
	if code := run(context.Background(), []string{"relaunch", "--startup", "--json"}, &out, &errOut, deps); code != ExitOK || count != 2 {
		t.Fatalf("startup launch: %d", code)
	}
	if _, err := parseGlobalOptions([]string{"status", "--startup"}); err != nil {
		t.Fatal(err)
	}
	if err := validateCommandArgs([]string{"status", "--startup"}); err == nil {
		t.Fatal("startup flag accepted for status")
	}
}

func TestRelaunchWithNewerAgent(t *testing.T) {
	base, dir := t.TempDir(), t.TempDir()
	for _, name := range []string{"krasis.exe", "krasis-cli.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("MZ-test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := launchrecord.Register(base, filepath.Join(dir, "krasis.exe"), 651, strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"newer", "changed instance", "invalid stage", "same", "older"} {
		t.Run(scenario, func(t *testing.T) {
			info := localapi.RuntimeInfo{SchemaVersion: localapi.RuntimeSchemaVersion, Protocol: localapi.AgentProtocol, Generation: 652, Build: strings.Repeat("b", 40), Instance: strings.Repeat("c", 32)}
			if scenario == "same" {
				info.Generation = 651
				info.Build = strings.Repeat("a", 40)
			}
			if scenario == "older" {
				info.Generation = 650
			}
			client := &stubClient{runtime: info}
			calls := 0
			deps := dependencies{localAppData: base, openClient: func(string) (apiClient, error) { return client, nil }, launch: func(path string) error {
				if path != "verified" {
					t.Fatal("wrong executable")
				}
				calls++
				return nil
			}}
			result, code, handled := relaunchUpdatedUI(context.Background(), deps, func(_ context.Context, b string, g int, revision string, start func(string) error) error {
				if b != base || g != 652 || revision != info.Build {
					t.Fatal("wrong stage selected")
				}
				if scenario == "changed instance" {
					client.runtime.Instance = strings.Repeat("d", 32)
				}
				if scenario == "invalid stage" {
					return os.ErrNotExist
				}
				return start("verified")
			})
			switch scenario {
			case "newer":
				if !handled || code != ExitOK || result.Generation != 652 || calls != 1 {
					t.Fatal(result, code, calls)
				}
			case "same", "older":
				if handled || calls != 0 {
					t.Fatal(result, calls)
				}
			default:
				if !handled || code != ExitUnsafeState || calls != 0 {
					t.Fatal("stale fallback allowed", result, code, calls)
				}
			}
		})
	}
}
