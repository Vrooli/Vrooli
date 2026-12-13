package scenario

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ValidateProfiles checks the owner-declared component/port allowlists used
// when a lifecycle instance selects a service profile. The default profile is
// mandatory so canonical live startup has an explicit, reviewable component
// set whenever profiles are enabled.
func (manifest ServiceManifest) ValidateProfiles() error {
	for componentName, component := range manifest.Components {
		if b := component.Build; b.Kind == "protoc_descriptor" {
			if component.Role != "asset" || len(component.Run.Argv) != 0 || !filepath.IsLocal(b.Dir) || b.Entry != "" || b.Output != "" || b.Outputs != nil || b.Reuse != "" {
				return fmt.Errorf("component %q protoc_descriptor requires a build-only asset with only a scenario-local build.dir", componentName)
			}
		}
		if len(component.Build.Tags) > 0 {
			if component.Build.Kind != "go_module" {
				return fmt.Errorf("component %q build.tags requires build.kind go_module", componentName)
			}
			seenTags := make(map[string]struct{}, len(component.Build.Tags))
			for _, tag := range component.Build.Tags {
				if !validGoBuildTag(tag) {
					return fmt.Errorf("component %q has invalid Go build tag %q", componentName, tag)
				}
				if _, exists := seenTags[tag]; exists {
					return fmt.Errorf("component %q repeats Go build tag %q", componentName, tag)
				}
				seenTags[tag] = struct{}{}
			}
		}
		if component.Build.SourceIdentitySymbol != "" {
			if component.Build.Kind != "go_module" {
				return fmt.Errorf("component %q source_identity_symbol requires build.kind go_module", componentName)
			}
			if !validGoLinkerSymbol(component.Build.SourceIdentitySymbol) {
				return fmt.Errorf("component %q has invalid source_identity_symbol", componentName)
			}
		}
	}
	if len(manifest.Profiles) == 0 {
		return nil
	}
	if _, ok := manifest.Profiles["default"]; !ok {
		return errors.New("profiles.default is required when component profiles are declared")
	}
	for name, profile := range manifest.Profiles {
		if !validProfileName(name) || name == "live" {
			return fmt.Errorf("profile name %q must be a lowercase slug other than live", name)
		}
		if len(profile.Components) == 0 {
			return fmt.Errorf("profile %q must declare at least one component", name)
		}
		componentSet := make(map[string]struct{}, len(profile.Components))
		usedPorts := map[string]struct{}{}
		for _, componentName := range profile.Components {
			if _, duplicate := componentSet[componentName]; duplicate {
				return fmt.Errorf("profile %q repeats component %q", name, componentName)
			}
			componentSet[componentName] = struct{}{}
			component, ok := manifest.Components[componentName]
			if !ok {
				return fmt.Errorf("profile %q references missing component %q", name, componentName)
			}
			if component.Role == "asset" {
				return fmt.Errorf("profile %q cannot launch build-only asset component %q", name, componentName)
			}
			if component.Run.Port != "" {
				if _, ok := manifest.Ports[component.Run.Port]; !ok {
					return fmt.Errorf("profile %q component %q references undeclared port %q", name, componentName, component.Run.Port)
				}
				usedPorts[component.Run.Port] = struct{}{}
			}
		}
		portSet := make(map[string]struct{}, len(profile.Ports))
		for _, portName := range profile.Ports {
			if _, duplicate := portSet[portName]; duplicate {
				return fmt.Errorf("profile %q repeats port %q", name, portName)
			}
			portSet[portName] = struct{}{}
			if _, ok := manifest.Ports[portName]; !ok {
				return fmt.Errorf("profile %q references missing port %q", name, portName)
			}
			if _, used := usedPorts[portName]; !used {
				return fmt.Errorf("profile %q declares port %q unused by its components", name, portName)
			}
		}
		for portName := range usedPorts {
			if _, declared := portSet[portName]; !declared {
				return fmt.Errorf("profile %q omits component port %q", name, portName)
			}
		}
	}
	return nil
}

func validGoBuildTag(tag string) bool {
	if tag == "" {
		return false
	}
	for i, r := range tag {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func validGoLinkerSymbol(symbol string) bool {
	separator := strings.LastIndexByte(symbol, '.')
	if separator <= 0 || separator == len(symbol)-1 {
		return false
	}
	for _, ch := range symbol[:separator] {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '.' || ch == '/' || ch == '-') {
			return false
		}
	}
	name := symbol[separator+1:]
	for i, ch := range name {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || (i > 0 && ch >= '0' && ch <= '9') {
			continue
		}
		return false
	}
	return true
}

func validProfileName(name string) bool {
	if name == "" || name[0] < 'a' || name[0] > 'z' || name[len(name)-1] == '-' || strings.Contains(name, "--") {
		return false
	}
	for _, ch := range name[1:] {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' {
			return false
		}
	}
	return true
}

func (cfg *CLIConfig) applyDefaults() {
	if cfg == nil {
		return
	}
	cfg.Command = strings.TrimSpace(cfg.Command)
	cfg.Adapter.Kind = strings.TrimSpace(cfg.Adapter.Kind)
	cfg.Adapter.ModuleDir = strings.TrimSpace(cfg.Adapter.ModuleDir)
	cfg.Artifacts.Manifest.Location = strings.TrimSpace(cfg.Artifacts.Manifest.Location)
	cfg.Artifacts.BuildMetadata.Location = strings.TrimSpace(cfg.Artifacts.BuildMetadata.Location)
	if cfg.Distribution != nil {
		cfg.Distribution.Kind = strings.TrimSpace(cfg.Distribution.Kind)
		cfg.Distribution.ArtifactName = strings.TrimSpace(cfg.Distribution.ArtifactName)
	}
	if cfg.SourceBuild != nil {
		cfg.SourceBuild.Kind = strings.TrimSpace(cfg.SourceBuild.Kind)
	}
	cfg.Invoke.Kind = strings.TrimSpace(cfg.Invoke.Kind)
	cfg.Invoke.Command = strings.TrimSpace(cfg.Invoke.Command)
	if cfg.Enabled && cfg.Artifacts.Manifest.Location == "" {
		cfg.Artifacts.Manifest.Location = CLIArtifactLocationSibling
	}
	if cfg.Enabled && cfg.Artifacts.BuildMetadata.Location == "" {
		cfg.Artifacts.BuildMetadata.Location = CLIArtifactLocationSibling
	}
	if cfg.Enabled && cfg.Invoke.Kind == "" {
		cfg.Invoke.Kind = CLIInvokeInstalledCommand
	}
	if cfg.Enabled && cfg.Invoke.Command == "" {
		cfg.Invoke.Command = cfg.Command
	}
}

func (cfg *CLIConfig) ApplyDefaultsForManifest() {
	cfg.applyDefaults()
}

func (cfg CLIConfig) Validate() error {
	if !cfg.Enabled {
		return nil
	}
	if strings.TrimSpace(cfg.Command) == "" {
		return errors.New("command is required when cli.enabled=true")
	}
	switch cfg.Adapter.Kind {
	case CLIKindGoModule:
		if cfg.Adapter.ModuleDir == "" {
			return errors.New("adapter.module_dir is required for cli.adapter.kind=go_module")
		}
	default:
		return fmt.Errorf("unsupported cli.adapter.kind %q", cfg.Adapter.Kind)
	}
	switch cfg.Invoke.Kind {
	case CLIInvokeInstalledCommand:
	default:
		return fmt.Errorf("unsupported cli.invoke.kind %q", cfg.Invoke.Kind)
	}
	if strings.TrimSpace(cfg.Invoke.Command) == "" {
		return errors.New("cli.invoke.command is required when cli.enabled=true")
	}
	if cfg.Invoke.Command != cfg.Command {
		return errors.New("cli.invoke.command must match cli.command")
	}
	switch cfg.Artifacts.Manifest.Location {
	case "", CLIArtifactLocationSibling:
	default:
		return fmt.Errorf("unsupported cli.artifacts.manifest.location %q", cfg.Artifacts.Manifest.Location)
	}
	switch cfg.Artifacts.BuildMetadata.Location {
	case "", CLIArtifactLocationSibling:
	default:
		return fmt.Errorf("unsupported cli.artifacts.build_metadata.location %q", cfg.Artifacts.BuildMetadata.Location)
	}
	if cfg.Distribution != nil {
		if cfg.Distribution.Kind != CLIDistributionPrebuiltArtifact {
			return fmt.Errorf("unsupported cli.distribution.kind %q", cfg.Distribution.Kind)
		}
		if cfg.Distribution.ArtifactName == "" {
			return errors.New("distribution.artifact_name is required for prebuilt_artifact")
		}
		if !strings.Contains(cfg.Distribution.ArtifactName, "${os}") || !strings.Contains(cfg.Distribution.ArtifactName, "${arch}") {
			return errors.New("distribution.artifact_name must contain ${os} and ${arch}")
		}
	}
	if cfg.SourceBuild == nil || cfg.SourceBuild.Kind != CLIKindGoModule {
		return errors.New("cli.source_build.kind=go_module is required when cli.enabled=true")
	}
	if cfg.Freshness == nil || len(cfg.Freshness.Inputs) == 0 {
		return errors.New("cli.freshness.inputs is required when cli.enabled=true")
	}
	return nil
}
