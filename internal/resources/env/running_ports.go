package env

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/process"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// The files and variables by which a managed service's process is known to be
// the one Vrooli started.
const (
	ManagedServiceStateFile         = "managed-service.json"
	ManagedServiceOwnershipTokenEnv = "VROOLI_MANAGED_SERVICE_INSTANCE_TOKEN"
)

// ManagedServiceTokenHash is how the state file holds the ownership token.
func ManagedServiceTokenHash(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

// WithRunningPorts answers the manifest with the ports of the process that is
// running now. A port declared anew takes effect at the next start; until then
// the running service is at the port it was started with, which its environment
// says. Without a running process that proves to be this service (none, one
// that cleared its environment, or one this account may not read), the manifest
// answers unchanged. A health check that names a declared port on the loopback
// address follows it: asking the declared one would ask whoever else is there.
func WithRunningPorts(home string, resourceManifest manifestpkg.ResourceManifest) manifestpkg.ResourceManifest {
	if resourceManifest.ManagedService == nil || len(resourceManifest.Ports) == 0 {
		return resourceManifest
	}
	paths, err := resolveResourceStoragePaths(home, resourceManifest.Name)
	if err != nil {
		return resourceManifest
	}
	raw, err := os.ReadFile(filepath.Join(paths.StateDir, ManagedServiceStateFile))
	if err != nil {
		return resourceManifest
	}
	var state struct {
		PID                int    `json:"pid"`
		OwnershipTokenHash string `json:"ownership_token_hash"`
	}
	if json.Unmarshal(raw, &state) != nil || state.PID <= 0 {
		return resourceManifest
	}
	running, err := process.ReadEnvironment(state.PID)
	if err != nil || ManagedServiceTokenHash(running[ManagedServiceOwnershipTokenEnv]) != state.OwnershipTokenHash {
		return resourceManifest
	}
	upstream := ""
	if network := resourceManifest.ActivityNetwork; network != nil {
		upstream = strings.TrimSpace(network.UpstreamPortName)
	}
	resourceManifest.Ports = slices.Clone(resourceManifest.Ports)
	moved := map[string]string{}
	for i := range resourceManifest.Ports {
		port := &resourceManifest.Ports[i]
		value, err := strconv.Atoi(running[resourcedeployment.ServicePortEnvironmentName(port.Name)])
		if err != nil || value <= 0 {
			continue
		}
		// The same field manifestpkg.RuntimePortValue reads.
		if was := manifestpkg.RuntimePortValue(resourceManifest, *port); was > 0 && was != value {
			moved[strconv.Itoa(was)] = strconv.Itoa(value)
		}
		if upstream != "" && strings.TrimSpace(port.Name) == upstream {
			port.Container = value
		} else {
			port.Host = value
		}
	}
	if len(moved) > 0 {
		resourceManifest.HealthChecks = slices.Clone(resourceManifest.HealthChecks)
		for i := range resourceManifest.HealthChecks {
			check := &resourceManifest.HealthChecks[i]
			check.Target = loopbackPort.ReplaceAllStringFunc(check.Target, func(found string) string {
				parts := loopbackPort.FindStringSubmatch(found)
				if value, ok := moved[parts[2]]; ok {
					return parts[1] + value + parts[3]
				}
				return found
			})
		}
	}
	return resourceManifest
}

var loopbackPort = regexp.MustCompile(`((?:127\.0\.0\.1|localhost):)(\d+)(/|$)`)
