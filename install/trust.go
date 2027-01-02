// Package installtrust provides the same public release key the installer
// shims and the release producer verify. It contains no signing material.
package installtrust

import _ "embed"

//go:embed vrooli-release.pub
var releasePublicPEM string

func ReleasePublicKey() []byte { return []byte(releasePublicPEM) }
