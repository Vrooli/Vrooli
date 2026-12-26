package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"
)

// The lock file is outside the removable staging tree and deliberately remains
// on disk after unlock: unlinking a lock file lets two processes lock distinct
// inodes under the same name. The kernel releases the lock on process exit.
func stageLockPath(stage string, create bool) (string, error) {
	parent, err := filepath.Abs(filepath.Dir(stage))
	if err != nil {
		return "", err
	}
	if create {
		if err := corestorage.EnsureDirectory(parent, 0o755); err != nil {
			return "", err
		}
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(parent, ".stage-locks")
	if create {
		if err := corestorage.EnsureDirectory(dir, 0o700); err != nil {
			return "", err
		}
	}
	// Distinct source revisions have different staging names but publish to the
	// same destination. Serialize them and the matching .previous set-aside.
	name := strings.TrimSuffix(filepath.Base(stage), PreviousSuffix)
	if match := stageNamePattern.FindStringSubmatch(name); match != nil {
		name = "destination:" + match[1]
	} else {
		name = "stage:" + name
	}
	// Case-insensitive filesystems can treat differently cased destination
	// names as the same directory. Conservatively serialize those names on all
	// platforms so the lock remains safe when a volume moves between systems.
	name = strings.ToLower(name)
	sum := sha256.Sum256([]byte(name))
	return filepath.Join(dir, hex.EncodeToString(sum[:])+".lock"), nil
}
