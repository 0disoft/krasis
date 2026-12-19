package residentagent

import (
	"context"
	"testing"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

func TestOnlyExplicitLocalConnectRearmsPausedWatch(t *testing.T) {
	for _, mode := range []string{"local", "automatic", "rejected"} {
		t.Run(mode, func(t *testing.T) {
			store, _, next := switchTrust()
			o := testOperations(t, func(ctx context.Context, _ string, _ agent.SupervisorObserver) error {
				<-ctx.Done()
				return context.Cause(ctx)
			})
			o.trust = store
			o.localAppData = t.TempDir()
			if err := appsettings.PauseRecovery(o.localAppData, true); err != nil {
				t.Fatal(err)
			}
			next.AutomaticResume = mode == "automatic"
			if mode == "rejected" {
				next.Fingerprint = "different"
			}
			r, err := o.Connect(t.Context(), next)
			if err != nil || (r.Code == "connect_started") != (mode != "rejected") {
				t.Fatal(r, err)
			}
			defer o.Disconnect(t.Context(), localapi.OperationRequest{})
			if paused, err := appsettings.RecoveryPaused(o.localAppData); err != nil || paused != (mode != "local") {
				t.Fatal(paused, err)
			}
		})
	}
}
