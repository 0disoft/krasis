package agent

import (
	"errors"
	"time"
)

func lostLocalTrust(err error) bool {
	return errors.Is(err, ErrSessionTrustRevoked) || errors.Is(err, ErrSessionTrustMissing)
}

// A failed handshake may be a different host at the old address. Only an
// authoritative local trust verdict can retire the pairing's retry loop.
// Slow probes still allow discovery and can be interrupted by a fresh signal.
func (c SupervisorConfig) retryDelay(attempt uint32, failure FailureDescriptor) (time.Duration, error) {
	return c.pacedDelay(attempt, failure, false)
}

func (c SupervisorConfig) acquisitionDelay(attempt uint32, failure FailureDescriptor) (time.Duration, error) {
	return c.pacedDelay(attempt, failure, true)
}

func (c SupervisorConfig) pacedDelay(attempt uint32, failure FailureDescriptor, acquiring bool) (time.Duration, error) {
	policy := c.Backoff
	slow := c.LinkDown != nil && c.LinkDown()
	switch failure.Code {
	case "network_access_denied", "tls_certificate_time_invalid", "tls_certificate_invalid", "tls_untrusted", "tls_identity_mismatch", "tls_version_rejected", "tls_alpn_rejected", "tls_chain_unverified", "tls_role_rejected":
		slow = true
	}
	if slow {
		policy.Initial = policy.Maximum
	}
	delay, err := policy.delay(attempt, c.Random)
	if err == nil && acquiring && !slow && c.RecentRetry != nil && !c.recentUntil.IsZero() {
		if now := c.Now(); now.Before(c.recentUntil) {
			if limit := c.RecentRetry(now); limit > 0 {
				delay = min(delay, limit)
			}
		}
	}
	return delay, err
}
