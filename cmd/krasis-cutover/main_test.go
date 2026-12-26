//go:build workspace_preview && (linux || windows)

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

func TestExplicitConfirmation(t *testing.T) {
	for _, input := range []string{"", "\n", "withdraw\n", "activate\n"} {
		var out bytes.Buffer
		count := 0
		q := localapi.CutoverRequest{Intent: "activate"}
		q.Review.Send.Input = true
		digest := strings.Repeat("b", 64)
		call := func(ctx context.Context, req localapi.CutoverRequest) (localapi.CutoverResult, error) {
			count++
			if count == 1 {
				return localapi.CutoverResult{Code: "review", Edge: "LEFT", Approval: digest}, nil
			}
			if req.Approval != digest || !req.Review.Send.Input {
				t.Fatal("review changed")
			}
			return localapi.CutoverResult{Code: "activated"}, nil
		}
		code := confirm(t.Context(), call, q, strings.NewReader(input), &out)
		approved := input == "activate\n"
		if (count == 2) != approved || (code == 0) != approved || !strings.Contains(out.String(), "LEFT") || !strings.Contains(out.String(), "Input:true") || strings.Contains(out.String(), digest) {
			t.Fatal(count, code, out.String())
		}
	}
}

func TestExplicitConfirmationNative(t *testing.T) {
	for _, tc := range []struct {
		input, result string
		want          int
	}{{"activate", "input_starting", 2}, {"input", "activated", 1}, {"input", "input_starting", 0}} {
		var out bytes.Buffer
		calls := 0
		call := func(_ context.Context, q localapi.CutoverRequest) (localapi.CutoverResult, error) {
			calls++
			if calls == 1 {
				return localapi.CutoverResult{Code: "review", Approval: strings.Repeat("b", 64)}, nil
			}
			return localapi.CutoverResult{Code: tc.result}, nil
		}
		code := confirm(t.Context(), call, localapi.CutoverRequest{Intent: "input"}, strings.NewReader(tc.input+"\n"), &out)
		if code != tc.want || !strings.Contains(out.String(), "real keyboard") || (calls == 2) != (tc.input == "input") {
			t.Fatal(code, calls, out.String())
		}
	}
}

func TestPreflightRejectsAmbiguousAlias(t *testing.T) {
	p := localapi.TrustedPeer{Alias: "target", Fingerprint: strings.Repeat("1", 64), AllowInboundControl: true}
	trust := localapi.Trust{Peers: []localapi.TrustedPeer{p}}
	if !uniqueTarget(trust, p.Alias, p.Fingerprint) || uniqueTarget(trust, "other", p.Fingerprint) {
		t.Fatal("alias")
	}
	trust.Peers = append(trust.Peers, p)
	if uniqueTarget(trust, p.Alias, p.Fingerprint) {
		t.Fatal("duplicate")
	}
}

func TestOriginalPairReviewAfterSwap(t *testing.T) {
	for _, phase := range []string{"swap_aborted", "swap_committed"} {
		g := &localapi.GroupStatus{Phase: phase, Schema: v2.Schema, ID: "a", AssignedID: "a", MultipleGroups: true}
		if !canReviewOriginal(g) {
			t.Fatal(phase)
		}
		g.Outstanding = true
		if canReviewOriginal(g) {
			t.Fatal("release unknown")
		}
		g.Outstanding = false
		g.MultipleGroups = false
		if canReviewOriginal(g) {
			t.Fatal("different target")
		}
		g.MultipleGroups = true
		g.AssignedID = "c"
		if canReviewOriginal(g) {
			t.Fatal("different group")
		}
	}
}

func TestInputV4Review(t *testing.T) {
	g := &localapi.GroupStatus{Schema: appsettings.InputTransitionSchema, Phase: "upgrade-v4_done", ID: strings.Repeat("1", 32)}
	if !canReviewOriginal(g) {
		t.Fatal("approved pair")
	}
	g.Outstanding = true
	if canReviewOriginal(g) {
		t.Fatal("unreleased pair")
	}
	g.Outstanding = false
	g.Phase = "rollback-v4_prepared"
	if canReviewOriginal(g) {
		t.Fatal("pending rollback")
	}
	g.Phase = "released"
	q := localapi.CutoverRequest{Group: &v2.Command{Group: g.ID}, Intent: "session-v4", MotionPort: 45010, ReplaceMotion: true, MotionAddress: "192.168.1.8"}
	var out bytes.Buffer
	call := func(_ context.Context, q localapi.CutoverRequest) (localapi.CutoverResult, error) {
		if q.Approval != "" {
			t.Fatal("legacy word authorized input")
		}
		return localapi.CutoverResult{Group: g, Code: "review", Approval: strings.Repeat("a", 64)}, nil
	}
	if confirm(t.Context(), call, q, strings.NewReader("session\n"), &out) != 2 || !strings.Contains(out.String(), "45010") || !strings.Contains(out.String(), "192.168.1.8:45010") || !strings.Contains(out.String(), "real keyboard") {
		t.Fatal(out.String())
	}
}

func TestSealedMotionDoesNotPromptForRetry(t *testing.T) {
	var out bytes.Buffer
	calls := 0
	code := confirm(t.Context(), func(context.Context, localapi.CutoverRequest) (localapi.CutoverResult, error) {
		calls++
		return localapi.CutoverResult{Code: "motion_sealed"}, nil
	}, localapi.CutoverRequest{Intent: "swap", JointMotion: true}, strings.NewReader("swap\n"), &out)
	if calls != 1 || code != 1 || !strings.Contains(out.String(), "Keep the journal intact") || strings.Contains(out.String(), "Retry") {
		t.Fatal(code, calls, out.String())
	}
}
