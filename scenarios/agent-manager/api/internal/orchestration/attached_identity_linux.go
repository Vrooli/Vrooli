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
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "environ"))
		if err != nil {
			continue
		}
		for _, value := range strings.Split(string(data), "\x00") {
			if strings.HasPrefix(value, "VROOLI_AGENT_IDENTITY_TOKEN=") {
				token := strings.TrimPrefix(value, "VROOLI_AGENT_IDENTITY_TOKEN=")
				if token != "" && identity.HashToken(token) == hash {
					return true
				}
			}
		}
	}
	return false
}
