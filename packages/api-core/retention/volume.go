package retention

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// VolumeAt reports an opaque filesystem identity and its allocation unit.
// For missing paths, the nearest existing directory sets the destination.
// Permission errors are not evidence that a path is missing.
func VolumeAt(path string) (string, uint64, error) {
	dir := path
	for {
		_, err := os.Stat(dir)
		if err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if !errors.Is(err, fs.ErrNotExist) || parent == dir {
			return "", 0, err
		}
		dir = parent
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", 0, err
	}
	id, unit, err := identifyVolume(real)
	if err != nil || id == "" || unit == 0 || unit > 64<<20 {
		return "", 0, errors.New("unavailable file system identity or allocation size")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))[:16], unit, nil
}
