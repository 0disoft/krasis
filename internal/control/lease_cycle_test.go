package control

import (
	"slices"
	"strconv"
	"testing"
)

// Exercise the model independently of physical capture and OS injection.
func TestAlternatingLeaseRecoveryCycles(t *testing.T) {
	current := InitialSnapshot()
	for i := range 10000 {
		session, lease := "session-"+strconv.Itoa(i), "lease-"+strconv.Itoa(i)
		step := func(event Event, state State, required Effect) {
			tr, err := Apply(current, event)
			if err != nil || tr.Next.State != state || tr.Next.Version != current.Version+1 ||
				required != "" && !slices.Contains(tr.Effects, required) {
				t.Fatalf("cycle %d after %+v event %+v got %+v, %v", i, current, event, tr, err)
			}
			current = tr.Next
		}
		if i%2 == 0 {
			step(Event{Kind: EventOutboundIntentDetected, SessionID: session}, StatePending, "")
			step(Event{Kind: EventOutboundLeaseGranted, SessionID: session, LeaseID: lease}, StateOutboundActive, EffectBeginOutbound)
		} else {
			step(Event{Kind: EventInboundLeasePrepared, SessionID: session, LeaseID: lease}, StateInboundPending, "")
			step(Event{Kind: EventInboundLeaseCommitted, SessionID: session, LeaseID: lease}, StateInboundActive, EffectBeginInbound)
		}
		if i%3 == 0 {
			step(Event{Kind: EventFaultDetected}, StateFault, EffectReleaseAll)
		} else {
			step(Event{Kind: EventRevokeRequested}, StateRevoking, EffectReleaseAll)
		}
		if i%5 == 0 {
			step(Event{Kind: EventReleaseAllFailed}, StateFault, EffectReleaseAll)
		}
		if _, err := Apply(current, Event{Kind: EventOutboundIntentDetected, SessionID: "new"}); err == nil {
			t.Fatalf("cycle %d allowed control before release", i)
		}
		step(Event{Kind: EventReleaseAllSucceeded}, StateLocal, EffectResumeLocal)
		if current.SessionID != "" || current.LeaseID != "" {
			t.Fatalf("cycle %d kept owner %+v", i, current)
		}
	}
}
