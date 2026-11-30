package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// A boot identity is available on Linux. Other platforms continue to clean up
// on normal exit, but never infer that scratch from a prior process is safe to
// remove. A machine ID prevents one host from deleting another host's work on
// a shared filesystem.
type videoBootIdentity struct {
	Machine string `json:"machine"`
	Boot    string `json:"boot"`
}

const videoScratchMarker = ".video-scratch-owner.json"

func currentVideoBootIdentity() (videoBootIdentity, bool) {
	machine, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return videoBootIdentity{}, false
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return videoBootIdentity{}, false
	}
	m, err := uuid.Parse(strings.TrimSpace(string(machine)))
	if err != nil || m == uuid.Nil {
		return videoBootIdentity{}, false
	}
	b, err := uuid.Parse(strings.TrimSpace(string(boot)))
	if err != nil || b == uuid.Nil {
		return videoBootIdentity{}, false
	}
	return videoBootIdentity{Machine: m.String(), Boot: b.String()}, true
}

// markVideoScratch must run before staging media. An incomplete marker is
// deliberately not recoverable and is left for an operator to inspect.
func markVideoScratch(dir string, identity videoBootIdentity) error {
	data, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, videoScratchMarker), data, 0600)
}

// recoverPreviousBootVideoScratch only removes directories created by this
// code on this machine in a different boot. The boot boundary proves local
// writers from that attempt are gone; same-boot crashes, unknown markers,
// legacy scratch, and directories belonging to other machines remain intact.
// Disk receipts are deliberately not settled here.
func recoverPreviousBootVideoScratch(root string, identity videoBootIdentity) (int, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, err
	}
	var errs []error
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !strings.HasPrefix(name, ".video-edit-") {
			continue
		}
		suffix := strings.TrimPrefix(name, ".video-edit-")
		if len(suffix) <= 37 || suffix[36] != '-' {
			continue
		}
		if _, err := uuid.Parse(suffix[:36]); err != nil {
			continue
		}
		dir := filepath.Join(root, name)
		marker := filepath.Join(dir, videoScratchMarker)
		stat, err := os.Lstat(marker)
		if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > 1024 {
			continue
		}
		data, err := os.ReadFile(marker)
		if err != nil {
			errs = append(errs, fmt.Errorf("read video scratch marker %s: %w", name, err))
			continue
		}
		var owner videoBootIdentity
		if json.Unmarshal(data, &owner) != nil || owner.Machine != identity.Machine {
			continue
		}
		old, err := uuid.Parse(owner.Boot)
		if err != nil || old == uuid.Nil || old.String() == identity.Boot {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			errs = append(errs, fmt.Errorf("remove previous-boot video scratch %s: %w", name, err))
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}
