package residentagent

import (
	"context"
	"errors"
	"testing"
)

func TestRecoveryHostFallback(t *testing.T) {
	for _, bad := range []bool{false, true} {
		f := newProductDialFixture()
		f.source.discover = func(context.Context) ([]string, error) { return nil, errors.New("broadcast unavailable") }
		f.source.hint = func(context.Context, string) []string { return []string{"127.0.0.2:4242"} }
		if bad {
			f.source.fingerprint = "different"
		}
		conn, err := f.source.next(t.Context(), f.options)
		if bad {
			if err == nil || f.saves != 0 {
				t.Fatal("changed peer")
			}
			continue
		}
		if conn == nil || err != nil || f.saves != 1 || f.dials != 2 {
			t.Fatal(err, f.saves, f.dials)
		}
	}
}
