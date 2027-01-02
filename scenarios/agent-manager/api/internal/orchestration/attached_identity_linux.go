//go:build linux

package orchestration

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"agent-manager/internal/identity"
)

func attachedIdentityAlive(hash string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err == nil && processHasRunIdentity(pid, hash) {
			return true
		}
	}
	return false
}

// Compare the exact inherited baseline locally. Never return the process environment.
func processHasRunIdentity(pid int, hash string) bool {
	if pid <= 1 || hash == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
	if err != nil {
		return false
	}
	defer clear(data)
	for _, value := range strings.Split(string(data), "\x00") {
		if token, ok := strings.CutPrefix(value, "VROOLI_AGENT_IDENTITY_TOKEN="); ok {
			return token != "" && identity.HashToken(token) == hash
		}
	}
	return false
}
