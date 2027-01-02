package windowslifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"runtime"
)

// Platform is a read-only guest identity boundary. This package never launches
// an installer, uninstaller, recorder, shell or arbitrary process.
type Platform interface {
	Platform() (string, string)
	FileIdentity(path string) (digest string, size int64, err error)
}

type ReadOnlyPlatform struct{}

func DefaultPlatform() Platform { return ReadOnlyPlatform{} }

func (ReadOnlyPlatform) Platform() (string, string) { return runtime.GOOS, runtime.GOARCH }

func (ReadOnlyPlatform) FileIdentity(path string) (string, int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", 0, fmt.Errorf("artifact must be a regular non-reparse file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", 0, err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), info.Size(), nil
}
