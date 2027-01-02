package scenario

import (
	"fmt"
	"strings"
)

// ComponentProfile is an owner-declared alternative process set for a
// scenario instance. Profile selection never accepts caller-provided
// environment values or endpoints; component environment and port wiring
// remain in their normal service-manifest declarations.
type ComponentProfile struct {
	Components []string `json:"components"`
	Ports      []string `json:"ports"`
}

// SelectProfile returns an instance whose components and ports are limited to
// one owner-declared profile. Services without profiles retain the historical
// behavior for every instance variant. The canonical live instance selects
// the required "default" profile; every non-live variant must exactly name a
// declared profile.
func (s Scenario) SelectProfile(variant string) (Scenario, error) {
	s.Variant = variant
	name := strings.ToLower(strings.TrimSpace(variant))
	if name == "" || name == "live" {
		name = "default"
	}
	if s.Profile != "" {
		if s.Profile == name {
			return s, nil
		}
		return Scenario{}, fmt.Errorf("scenario %q already selected profile %q", s.Slug, s.Profile)
	}
	if len(s.Manifest.Profiles) == 0 {
		return s, nil
	}
	if err := s.Manifest.ValidateProfiles(); err != nil {
		return Scenario{}, fmt.Errorf("scenario %q has invalid component profiles: %w", s.Slug, err)
	}
	profile, ok := s.Manifest.Profiles[name]
	if !ok {
		return Scenario{}, fmt.Errorf("scenario %q has no declared component profile %q", s.Slug, name)
	}
	components := make(map[string]Component, len(profile.Components))
	ports := make(map[string]Port, len(profile.Ports))
	for _, componentName := range profile.Components {
		component, exists := s.Manifest.Components[componentName]
		if !exists {
			return Scenario{}, fmt.Errorf("scenario %q profile %q references missing component %q", s.Slug, name, componentName)
		}
		components[componentName] = component
	}
	for _, portName := range profile.Ports {
		port, exists := s.Manifest.Ports[portName]
		if !exists {
			return Scenario{}, fmt.Errorf("scenario %q profile %q references missing port %q", s.Slug, name, portName)
		}
		ports[portName] = port
	}
	manifest := s.Manifest
	if s.ProfileComponents == nil {
		s.ProfileComponents = make(map[string]Component, len(s.Manifest.Components))
		for componentName, component := range s.Manifest.Components {
			s.ProfileComponents[componentName] = component
		}
	}
	manifest.Components = components
	manifest.Ports = ports
	if health := manifest.HealthConfig(); health != nil {
		filtered := *health
		filtered.Endpoints = HealthEndpoints{
			API: health.Endpoints.API,
			UI:  health.Endpoints.UI,
		}
		if _, ok := ports["api"]; !ok {
			filtered.Endpoints.API = ""
		}
		if _, ok := ports["ui"]; !ok {
			filtered.Endpoints.UI = ""
		}
		filtered.Checks = make([]HealthCheck, 0, len(health.Checks))
		for _, check := range health.Checks {
			excluded := false
			for portName, port := range s.Manifest.Ports {
				if _, active := ports[portName]; !active && port.EnvVar != "" && strings.Contains(check.Target, "${"+port.EnvVar+"}") {
					excluded = true
					break
				}
			}
			if !excluded {
				filtered.Checks = append(filtered.Checks, check)
			}
		}
		manifest.Lifecycle.Health = &filtered
		if manifest.Health != nil {
			manifest.Health = &filtered
		}
	}
	s.Manifest = manifest
	s.Profile = name
	return s, nil
}

// Component is one long-running process owned by a scenario. Build declares
// the portable artifact and Run declares how that artifact is launched. It
// intentionally has no secret field: credentials and resource exports keep
// their existing authorities.
type Component struct {
	Role  string         `json:"role"`
	Build ComponentBuild `json:"build"`
	Run   ComponentRun   `json:"run"`
}

type ComponentBuild struct {
	Kind   string `json:"kind,omitempty"`
	Dir    string `json:"dir,omitempty"`
	Entry  string `json:"entry,omitempty"`
	Output string `json:"output,omitempty"`
	Reuse  string `json:"reuse,omitempty"`
	// SourceIdentitySymbol names a Go string variable to stamp with the
	// lifecycle-computed source identity during a go_module build.
	SourceIdentitySymbol string `json:"source_identity_symbol,omitempty"`
	// Tags selects Go build constraints for this component artifact. It is part
	// of both the build command and its freshness identity.
	Tags []string `json:"tags,omitempty"`
	// Outputs declares additional artifacts produced by the same component
	// build. Entry and Output remain the primary target for compatibility;
	// additional targets are built and fingerprinted by the lifecycle as part
	// of the same typed component contract.
	Outputs []ComponentBuildOutput `json:"outputs,omitempty"`
}

type ComponentBuildOutput struct {
	Entry  string `json:"entry,omitempty"`
	Output string `json:"output"`
}

type ComponentRun struct {
	// ArtifactHealthCheck names the health check serving this component's
	// embedded source identity, independently of its role or build provider.
	ArtifactHealthCheck string                `json:"artifact_health_check,omitempty"`
	Argv                []string              `json:"argv"`
	CWD                 string                `json:"cwd,omitempty"`
	Env                 map[string]string     `json:"env,omitempty"`
	Port                string                `json:"port,omitempty"`
	DataDirs            []string              `json:"data_dirs,omitempty"`
	LogDir              string                `json:"log_dir,omitempty"`
	Readiness           *ComponentReadiness   `json:"readiness,omitempty"`
	DependsOn           []ComponentDependency `json:"depends_on,omitempty"`
	SupervisedBy        string                `json:"supervised_by,omitempty"`
	Condition           *Condition            `json:"condition,omitempty"`
}

type ComponentReadiness struct {
	Type      string `json:"type"`
	Path      string `json:"path,omitempty"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

type ComponentDependency struct {
	Component string `json:"component"`
	Wait      string `json:"wait"`
}
