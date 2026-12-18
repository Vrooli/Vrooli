package lifecycle

import (
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/scenario"
)

func healthPortsFromEnv(manifest scenario.ServiceManifest, env map[string]string) map[string]int {
	ports := make(map[string]int)
	for _, key := range manifest.PortEnvVars() {
		if port, err := strconv.Atoi(strings.TrimSpace(env[key])); err == nil && port > 0 {
			ports[key] = port
		}
	}
	for key, value := range env {
		if _, exists := ports[key]; exists || !strings.HasSuffix(key, "_PORT") {
			continue
		}
		if port, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && port > 0 {
			ports[key] = port
		}
	}
	return ports
}
