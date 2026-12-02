//go:build (windows || linux) && desktop

package windowsassets

import _ "embed"

//go:embed krasis-source.png
var Icon []byte
