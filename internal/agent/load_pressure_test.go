package agent

import "github.com/0disoft/krasis/internal/transport"

// The comparison runner copies only the shared replay files into old trees.
// Each revision opts in to its own supported handshake features.
func init() { configureLoadTLS = transport.EnableInputPressure }
