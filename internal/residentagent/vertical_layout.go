package residentagent

import (
	"os"
	"runtime"
	"strings"

	"github.com/0disoft/krasis/internal/wininput"
)

func verticalLayoutSupported() bool {
	switch runtime.GOOS {
	case "windows":
		return true
	case "linux":
		if !wininput.IsWaylandSession() {
			return false
		}
		for _, desktop := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
			if strings.EqualFold(desktop, "GNOME") {
				return true
			}
		}
	}
	return false
}
