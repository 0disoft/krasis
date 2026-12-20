package residentagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/launchrecord"
)

func TestUpdateUIRecovery(t *testing.T) {
	for _, scenario := range []string{"lost workspace", "already promoted", "manual stop", "disabled", "paused", "cancel", "user quit during verify", "registered during verify", "invalid bundle"} {
		t.Run(scenario, func(t *testing.T) {
			base := t.TempDir()
			register := func(g int) {
				dir := t.TempDir()
				for _, name := range []string{"krasis.exe", "krasis-cli.exe"} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte("MZ-test"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if err := launchrecord.Register(base, filepath.Join(dir, "krasis.exe"), g, strings.Repeat("a", 40)); err != nil {
					t.Fatal(err)
				}
			}
			register(651)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			saved := appsettings.Resume{Alias: "peer", Fingerprint: strings.Repeat("b", 64)}
			switch scenario {
			case "already promoted":
				register(652)
			case "manual stop":
				saved = appsettings.Resume{ManualStop: true}
			case "disabled":
				if err := appsettings.Save(base, appsettings.Settings{Schema: appsettings.Schema, StartAtLogin: false, AutoUpdate: true}); err != nil {
					t.Fatal(err)
				}
			case "paused":
				if err := appsettings.PauseRecovery(base, true); err != nil {
					t.Fatal(err)
				}
			case "cancel":
				cancel()
			}
			if err := appsettings.SaveResume(base, saved); err != nil {
				t.Fatal(err)
			}
			calls, starts := 0, 0
			invalid := errors.New("invalid stage")
			err := recoverUpdatedUI(ctx, base, 652, 0, func(_ context.Context, launch func(string) error) error {
				calls++
				switch scenario {
				case "user quit during verify":
					for _, paused := range []bool{true, false} {
						if err := appsettings.PauseRecovery(base, paused); err != nil {
							t.Fatal(err)
						}
					}
				case "registered during verify":
					register(652)
				case "invalid bundle":
					return invalid
				}
				return launch("verified")
			}, func(path, token string) error {
				starts++
				if path != "verified" || !appsettings.RecoveryCurrent(base, token) {
					t.Fatal("wrong workspace or stale recovery")
				}
				return nil
			})
			wantCalls, wantStarts := 0, 0
			switch scenario {
			case "lost workspace":
				wantCalls, wantStarts = 1, 1
			case "user quit during verify", "registered during verify", "invalid bundle":
				wantCalls = 1
			}
			if calls != wantCalls || starts != wantStarts || (scenario == "invalid bundle" && !errors.Is(err, invalid)) || (scenario != "invalid bundle" && err != nil) {
				t.Fatal(calls, starts, err)
			}
			if after, e := appsettings.LoadResume(base); e != nil || after != saved {
				t.Fatal("resume changed", after, e)
			}
		})
	}
}
