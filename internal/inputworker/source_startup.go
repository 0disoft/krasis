package inputworker

import (
	"bytes"
	"context"
	"io"
	"net"
	"time"

	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/wininput"
)

// Capture has no preloaded worker. The service receives the lease, prepares
// a console process, then authenticates and binds it under separate budgets.
// Only the READY read spans those phases. Never extend a parent deadline.
const sourceReadyTimeout = 3 * startupTimeout

func setSourceStartupDeadlines(ctx context.Context, stream net.Conn) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return ErrAuthority
	}
	if err := stream.SetReadDeadline(deadline); err != nil {
		return err
	}
	write := time.Now().Add(startupTimeout)
	if deadline.Before(write) {
		write = deadline
	}
	return stream.SetWriteDeadline(write)
}

// Native desktop switching can finish a clean source child before it announces
// readiness. Accept only its explicit retirement proof, never an idle event or
// an arbitrary frame as startup success.
func readSourceStartup(reader io.Reader, binding Binding) (*handoff.StartupProfile, bool, error) {
	var prefix [8]byte
	if _, err := io.ReadFull(reader, prefix[:]); err != nil {
		return nil, false, err
	}
	if string(prefix[:4]) != "KSC1" {
		profile, err := readStartupReady(io.MultiReader(bytes.NewReader(prefix[:]), reader))
		return profile, false, err
	}
	p, err := readSourcePacket(io.MultiReader(bytes.NewReader(prefix[:]), reader))
	if err != nil || p.kind != sourceRetired || p.binding != binding || p.sequence != 1 {
		return nil, false, ErrProtocol
	}
	if p.status != 0 {
		// An authenticated failed retirement is valid framing, but never proof
		// of joined native owners. Preserve the same cleanup failure as the
		// live reader instead of disguising it as a protocol violation.
		return nil, false, ErrRecovery
	}
	if p.op == 1 {
		return nil, false, wininput.ErrEmergencyRelease
	}
	return nil, true, nil
}
