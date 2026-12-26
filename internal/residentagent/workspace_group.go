//go:build linux || windows

package residentagent

import (
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// GroupRun is supplied locally. Rect is the destination's own monitor
// geometry, never a rectangle received from the source.
type GroupRun struct {
	Command  v2.Command
	Samples  <-chan transport.Sample
	Relative bool
	Rect     control.MonitorRect
}

func (l *pairLink) cursorStream(b v1.Binding) *transport.CursorStream {
	return transport.NewCursorStream(b, l.doc.Spaces[b.Workspace].Routes[b.Route].To.Display, l.group.Relative)
}
func (l *pairLink) reserve(term uint64, sending bool) error {
	if l.group == nil {
		return l.journal.Reserve(term, sending)
	}
	if term != l.group.Command.Expected+1 {
		return v1.ErrStale
	}
	return l.journal.ReserveGroup(l.group.Command, sending)
}
func (l *pairLink) releaseGroup(term uint64) error {
	if l.group == nil {
		return l.journal.Released(term)
	}
	if term != l.group.Command.Expected+1 {
		return v1.ErrStale
	}
	return l.journal.ReleaseGroup(l.group.Command)
}
