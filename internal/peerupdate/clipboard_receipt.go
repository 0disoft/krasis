package peerupdate

import "time"

const clipboardReceiptGeneration = 622

// A transport ACK also covers duplicates discarded by the receiver. Only
// advertise a native receipt for a value actually admitted by this peer.
func (m *Manager) imageReceipt(peer string, now time.Time) string {
	c := &m.clipboard
	c.mu.Lock()
	defer c.mu.Unlock()
	if peer == "" || c.peer != peer || !now.Before(c.activeUntil) || !c.imageAllowed ||
		c.transfer.Direction != "RECEIVE" || !validID(c.transferID, 32) ||
		(c.transfer.Format != "png" && c.transfer.Format != "dib") || now.Sub(c.transferStep) > 10*time.Second {
		return ""
	}
	m.expireClipboardIncomingLocked()
	switch c.transfer.State {
	case "READY":
		if c.in != nil && c.in.ID == c.transferID {
			return "received:" + c.transferID
		}
	case "APPLIED":
		if access := c.observedAccessLocked(now); access == "" || access == ClipboardReady {
			return "ready:" + c.transferID
		}
	case "FAILED":
		if c.transfer.Code == "apply_failed" || c.transfer.Code == "apply_expired" {
			return "failed:" + c.transferID
		}
	}
	return ""
}

// Only the desktop projection sees the receipt. Never expose the transfer
// ID or promote a generic desktop heartbeat to evidence of native delivery.
func (c *clipboardState) projectReceipt(v ClipboardTransfer, remote peerObservation, now time.Time) ClipboardTransfer {
	if v.Direction != "SEND" || v.State != "SENT" || (v.Format != "png" && v.Format != "dib") ||
		!validID(c.transferID, 32) || !remote.info.Clipboard || remote.info.Generation < clipboardReceiptGeneration ||
		remote.at.Before(c.transferAt) || remote.at.After(now) || now.Sub(remote.at) > 6*time.Second {
		return v
	}
	switch remote.info.ClipboardReceipt {
	case "ready:" + c.transferID:
		if access := remote.info.Features.ClipboardAccess; access == "" || access == ClipboardReady {
			v.State = "PEER_READY"
		}
	case "received:" + c.transferID:
		v.State = "PEER_RECEIVED"
	case "failed:" + c.transferID:
		v.State = "FAILED"
		v.Code = "peer_apply_failed"
	}
	return v
}
