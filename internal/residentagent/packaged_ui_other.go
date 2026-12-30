//go:build !linux

package residentagent

import "github.com/0disoft/krasis/internal/launchrecord"

func packagedUIPath() (string, error) { return "", launchrecord.ErrMissing }
func packagedUIReady(uint32) bool     { return false }
