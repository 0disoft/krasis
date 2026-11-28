package handoff

import (
	"context"
	"slices"
	"time"
)

var trustReadSteps = [...]string{
	"prelock", "prelock_parent_acl", "prelock_directory_open", "prelock_directory_acl",
	"prelock_parent_reparse", "prelock_parent_open_info", "prelock_parent_info",
	"prelock_parent_owner", "prelock_parent_acl_query", "prelock_parent_acl_check", "prelock_parent_close",
	"prelock_lockfile_open", "prelock_lockfile_acl", "lock",
	"store_read", "store_read_open", "store_read_acl", "store_read_bytes", "store_read_decode", "store_read_close",
	"certificate", "certificate_open", "certificate_acl", "certificate_bytes", "certificate_close", "certificate_match",
}

// TrustReadProfile contains local microseconds for the matched inbound lease.
// The steps inside prelock, store_read and certificate overlap their totals.
type TrustReadProfile map[string]uint32

func (p TrustReadProfile) valid(role string) bool {
	if p == nil {
		return true
	}
	if role != "receiver" || len(p) == 0 || len(p) > len(trustReadSteps) {
		return false
	}
	for step, micros := range p {
		if !slices.Contains(trustReadSteps[:], step) || micros > uint32(Window.Microseconds()) {
			return false
		}
	}
	return true
}

func HasAttempt(ctx context.Context) bool {
	return getAttempt(ctx) != nil
}

func RecordTrustRead(ctx context.Context, durations map[string]time.Duration) {
	s, a := getSession(ctx), getAttempt(ctx)
	if s == nil || a == nil {
		return
	}
	p := make(TrustReadProfile)
	for _, step := range trustReadSteps {
		if elapsed, ok := durations[step]; ok && elapsed >= 0 {
			p[step] = uint32(min(elapsed, Window).Microseconds())
		}
	}
	s.collector.mu.Lock()
	defer s.collector.mu.Unlock()
	if p.valid(a.summary.Role) && exchangeActive(s, a) && a.summary.TrustRead == nil {
		a.summary.TrustRead = &p
	}
}
