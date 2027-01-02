package scenario

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	scenarioStatusUnhealthy = "unhealthy"
	scenarioStatusRunning   = "running"
)

func (manifest ServiceManifest) HealthConfig() *HealthConfig {
	if manifest.Lifecycle.Health != nil {
		return manifest.Lifecycle.Health
	}
	return manifest.Health
}

func (manifest ServiceManifest) PortEnvVars() []string {
	ports := manifest.SortedPorts()
	keys := make([]string, 0, len(ports))
	for _, port := range ports {
		if port.EnvVar != "" {
			keys = append(keys, port.EnvVar)
		}
	}
	return keys
}

func (manifest ServiceManifest) PortEnvVar(portName string) string {
	definition, ok := manifest.Ports[portName]
	if !ok {
		return ""
	}
	if definition.EnvVar != "" {
		return definition.EnvVar
	}
	return strings.ToUpper(strings.ReplaceAll(portName, "-", "_")) + "_PORT"
}

func (manifest ServiceManifest) SortedPorts() []PortSummary {
	names := make([]string, 0, len(manifest.Ports))
	for name := range manifest.Ports {
		names = append(names, name)
	}
	slices.Sort(names)

	ports := make([]PortSummary, 0, len(names))
	for _, name := range names {
		definition := manifest.Ports[name]
		envVar := definition.EnvVar
		if envVar == "" {
			envVar = strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_PORT"
		}
		ports = append(ports, PortSummary{
			Name:        name,
			EnvVar:      envVar,
			Description: definition.Description,
			Range:       definition.Range,
			FixedPort:   definition.Port,
		})
	}
	return ports
}

func (manifest ServiceManifest) PhaseSummaries() []PhaseSummary {
	phases := []struct {
		name  string
		phase Phase
	}{
		{name: "setup", phase: manifest.Lifecycle.Setup},
		{name: "develop", phase: manifest.Lifecycle.Develop},
		{name: "build", phase: manifest.Lifecycle.Build},
		{name: "deploy", phase: manifest.Lifecycle.Deploy},
		{name: "clean", phase: manifest.Lifecycle.Clean},
		{name: "backup", phase: manifest.Lifecycle.Backup},
		{name: "restore", phase: manifest.Lifecycle.Restore},
		{name: "production", phase: manifest.Lifecycle.Production},
		{name: "stop", phase: manifest.Lifecycle.Stop},
	}

	summaries := make([]PhaseSummary, 0, len(phases))
	for _, phase := range phases {
		defined := len(phase.phase.Steps) > 0 || phase.phase.Description != ""
		summaries = append(summaries, PhaseSummary{
			Name:        phase.name,
			Description: phase.phase.Description,
			Steps:       len(phase.phase.Steps),
			Defined:     defined,
		})
	}
	return summaries
}

// ExpandTemplate resolves the manifest's closed ${NAME}/$NAME placeholder
// language. Every value must be present before expansion; shell defaults and
// dotted expression languages are deliberately rejected.
func ExpandTemplate(value string, environment map[string]string) (string, error) {
	var output strings.Builder
	for cursor := 0; cursor < len(value); {
		dollar := strings.IndexByte(value[cursor:], '$')
		if dollar < 0 {
			output.WriteString(value[cursor:])
			break
		}
		dollar += cursor
		output.WriteString(value[cursor:dollar])
		nameStart := dollar + 1
		if nameStart >= len(value) {
			return "", fmt.Errorf("invalid placeholder at byte %d", dollar)
		}
		nameEnd := nameStart
		if value[nameStart] == '{' {
			nameStart++
			closing := strings.IndexByte(value[nameStart:], '}')
			if closing < 0 {
				return "", fmt.Errorf("unterminated placeholder at byte %d", dollar)
			}
			nameEnd = nameStart + closing
			cursor = nameEnd + 1
		} else {
			for nameEnd < len(value) && isTemplateIdentifierByte(value[nameEnd], nameEnd == nameStart) {
				nameEnd++
			}
			cursor = nameEnd
		}
		name := value[nameStart:nameEnd]
		if !validTemplateIdentifier(name) {
			return "", fmt.Errorf("invalid placeholder %q", name)
		}
		resolved, ok := environment[name]
		if !ok {
			return "", fmt.Errorf("unresolved placeholder %s", name)
		}
		output.WriteString(resolved)
	}
	return output.String(), nil
}

func validTemplateIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for index := 0; index < len(value); index++ {
		if !isTemplateIdentifierByte(value[index], index == 0) {
			return false
		}
	}
	return true
}

func isTemplateIdentifierByte(value byte, first bool) bool {
	if value == '_' || value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z' {
		return true
	}
	return !first && value >= '0' && value <= '9'
}

func ExpandHealthTarget(target string, ports map[string]int) (string, error) {
	environment := make(map[string]string, len(ports))
	for key, port := range ports {
		environment[key] = strconv.Itoa(port)
	}
	return ExpandTemplate(target, environment)
}

func EvaluateHealth(health *HealthConfig, ports map[string]int) string {
	if health == nil || len(health.Checks) == 0 {
		return scenarioStatusRunning
	}

	criticalFailure := false
	nonCriticalFailure := false
	for _, check := range health.Checks {
		if err := PerformHealthCheck(check, ports); err != nil {
			if check.Critical {
				criticalFailure = true
			} else {
				nonCriticalFailure = true
			}
		}
	}

	switch {
	case criticalFailure:
		return scenarioStatusUnhealthy
	case nonCriticalFailure:
		return "degraded"
	default:
		return "healthy"
	}
}
