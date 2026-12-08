//go:build !linux

package residentagent

import (
	"context"

	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productidentity"
)

func startDesktopClipboard(context.Context, productidentity.Paths, *peerupdate.Manager) func() {
	return func() {}
}
