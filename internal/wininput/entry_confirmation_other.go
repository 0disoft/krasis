//go:build !windows

package wininput

import "github.com/0disoft/krasis/internal/application"

func defaultEntryPort() (application.CursorPositionPort, bool) { return nil, false }
