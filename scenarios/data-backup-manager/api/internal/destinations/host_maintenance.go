package destinations

import (
	"os"
	"path/filepath"
	"strings"
)

// HostMaintenancePermission reads the host's private opt-in at each scheduling
// decision. A checkout, restored catalog or a different disk cannot grant it.
// Maintain still checks repository health, first maintenance and write identity.
func HostMaintenancePermission(dir, volume string) func(Destination) bool {
	return func(d Destination) bool {
		if volume == "" || dir == "" || d.DeviceIdentity == nil || d.DeviceIdentity.UUID != volume || d.ID == "" {
			return false
		}
		path := filepath.Join(dir, "maintenance-destinations")
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 16384 {
			return false
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if line == volume+" "+d.ID {
				return true
			}
		}
		return false
	}
}
