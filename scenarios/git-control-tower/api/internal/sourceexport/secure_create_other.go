//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package sourceexport

import "fmt"

func secureCreateFileNoReplace(root, relative string, contents []byte, mode uint32) error {
	return fmt.Errorf("atomic no-replace destination writes are unsupported on this platform")
}
