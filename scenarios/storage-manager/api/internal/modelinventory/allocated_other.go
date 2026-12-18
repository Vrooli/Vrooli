//go:build !unix

package modelinventory

import (
	"errors"
	"io/fs"
)

func allocated(fs.FileInfo) (fileIdentity, int64, error) {
	return fileIdentity{}, 0, errors.New("allocated blocks and stable file identity are unavailable on this platform")
}
