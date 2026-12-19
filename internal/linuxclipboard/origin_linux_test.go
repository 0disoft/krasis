package linuxclipboard

import (
	"testing"

	"github.com/0disoft/krasis/internal/clipboardshelf"
)

func TestPortalOriginTakesPriorityOverPayload(t *testing.T) {
	for _, marker := range []string{clipboardshelf.RemoteMIME, clipboardshelf.PrivateMIME} {
		for _, mime := range []string{textMime, "image/png"} {
			if got := portalFormat([]string{mime, marker}); got != "" {
				t.Fatalf("selected %s despite %s", got, marker)
			}
			if got := portalFormat([]string{mime}); got != mime {
				t.Fatalf("unmarked %s missing", mime)
			}
		}
	}
}
