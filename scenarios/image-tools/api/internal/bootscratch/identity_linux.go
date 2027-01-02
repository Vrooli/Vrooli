//go:build linux

package bootscratch

import (
	"os"
	"strings"

	"github.com/google/uuid"
)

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
