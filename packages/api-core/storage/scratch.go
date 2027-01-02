package storage

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
)

// CreateScratchFile returns a seekable temporary file whose lifetime is
// bound to its open handle, even if the process exits abruptly. Close the
// file to release its space. Use CreateTempFile when a path must be shared.
func CreateScratchFile(prefix string) (*os.File, error) {
	if strings.ContainsAny(prefix, "/\\:") {
		return nil, os.ErrInvalid
	}
	file, err := openScratchFile(filepath.Join(os.TempDir(), prefix+rand.Text()))
	if err != nil {
		return nil, &Error{Kind: ErrIO, Message: "reserve private scratch file", Err: err}
	}
	return file, nil
}
