package scenario

import (
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
)

// ArtifactHealthChecks binds each identity-bearing artifact in a selected
// profile to exactly one probe. Existing stamped builds derive the check from
// their declared listener. Other build providers can opt in by check name.
func (m ServiceManifest) ArtifactHealthChecks() (map[int]string, error) {
	var bindings map[int]string
	for _, name := range slices.Sorted(maps.Keys(m.Components)) {
		c := m.Components[name]
		explicit := strings.TrimSpace(c.Run.ArtifactHealthCheck)
		if c.Run.ArtifactHealthCheck != explicit {
			return nil, fmt.Errorf("component %q has an invalid artifact_health_check name %q", name, c.Run.ArtifactHealthCheck)
		}
		if explicit == "" && strings.TrimSpace(c.Build.SourceIdentitySymbol) == "" {
			continue
		}
		var matches []int
		if h := m.HealthConfig(); h != nil {
			for i, check := range h.Checks {
				if kind := strings.TrimSpace(check.Type); kind != "" && kind != "http" {
					continue
				}
				if explicit != "" && check.Name != explicit {
					continue
				}
				if c.Run.Port != "" && !targetsPort(check.Target, m.PortEnvVar(c.Run.Port)) {
					continue
				}
				matches = append(matches, i)
			}
		}
		if len(matches) != 1 {
			return nil, fmt.Errorf("component %q requires exactly one HTTP health check for artifact identity, found %d (check run.port and run.artifact_health_check)", name, len(matches))
		}
		i := matches[0]
		if other, shared := bindings[i]; shared {
			return nil, fmt.Errorf("components %q and %q cannot share an artifact identity check", other, name)
		}
		if bindings == nil {
			bindings = make(map[int]string)
		}
		bindings[i] = name
	}
	return bindings, nil
}

// Match only the listener port, never a reference in a query or path.
func targetsPort(target, key string) bool {
	_, authority, ok := strings.Cut(target, "://")
	if !ok || key == "" {
		return false
	}
	if end := strings.IndexAny(authority, "/?#"); end >= 0 {
		authority = authority[:end]
	}
	_, port, err := net.SplitHostPort(authority)
	return err == nil && (port == "$"+key || port == "${"+key+"}")
}
