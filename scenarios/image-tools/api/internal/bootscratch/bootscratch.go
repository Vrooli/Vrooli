package bootscratch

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
type Identity struct {
	Machine string `json:"machine"`
	Boot    string `json:"boot"`
}

func CurrentIdentity() (Identity, bool) {
	machine, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return Identity{}, false
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return Identity{}, false
	}
	m, err := uuid.Parse(strings.TrimSpace(string(machine)))
	if err != nil || m == uuid.Nil {
		return Identity{}, false
	}
	b, err := uuid.Parse(strings.TrimSpace(string(boot)))
	if err != nil || b == uuid.Nil {
		return Identity{}, false
	}
	return Identity{Machine: m.String(), Boot: b.String()}, true
}

// Mark must run before staging media. An incomplete marker is
// deliberately not recoverable and is left for an operator to inspect.
func Mark(dir, marker string, identity Identity) error {
	data, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, marker), data, 0600)
}

// RecoverPreviousBoot only removes directories created by this
// code on this machine in a different boot. The boot boundary proves local
// writers from that attempt are gone; same-boot crashes, unknown markers,
// legacy scratch, and directories belonging to other machines remain intact.
// Disk receipts are deliberately not settled here.
func RecoverPreviousBoot(root, prefix, markerName string, identity Identity) (int, error) {
	return VisitPreviousBoot(root, prefix, markerName, identity, func(dir, _ string) error { return os.RemoveAll(dir) })
}

// VisitPreviousBoot validates ownership before handing each scratch directory
// and attempt ID to its owner. The visitor controls cleanup and receipt order.
func VisitPreviousBoot(root, prefix, markerName string, identity Identity, visit func(dir, attempt string) error) (int, error) {
	if visit == nil {
		return 0, errors.New("scratch recovery requires a visitor")
	}
	machine, machineErr := uuid.Parse(identity.Machine)
	boot, bootErr := uuid.Parse(identity.Boot)
	if machineErr != nil || bootErr != nil || machine == uuid.Nil || boot == uuid.Nil {
		return 0, errors.New("scratch recovery requires a valid machine and boot identity")
	}
	identity.Machine, identity.Boot = machine.String(), boot.String()
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, err
	}
	var errs []error
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !strings.HasPrefix(name, prefix) {
			continue
		}
		suffix := strings.TrimPrefix(name, prefix)
		if len(suffix) <= 37 || suffix[36] != '-' {
			continue
		}
		if _, err := uuid.Parse(suffix[:36]); err != nil {
			continue
		}
		dir := filepath.Join(root, name)
		marker := filepath.Join(dir, markerName)
		stat, err := os.Lstat(marker)
		if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > 1024 {
			continue
		}
		data, err := os.ReadFile(marker)
		if err != nil {
			errs = append(errs, fmt.Errorf("read scratch marker %s: %w", name, err))
			continue
		}
		var owner Identity
		if json.Unmarshal(data, &owner) != nil || owner.Machine != identity.Machine {
			continue
		}
		old, err := uuid.Parse(owner.Boot)
		if err != nil || old == uuid.Nil || old.String() == identity.Boot {
			continue
		}
		if err := visit(dir, suffix[:36]); err != nil {
			errs = append(errs, fmt.Errorf("remove previous-boot scratch %s: %w", name, err))
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}
