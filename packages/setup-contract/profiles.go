// Package setupcontract is the single authority for canonical Vrooli host
// setup profiles and environment names. The control-plane CLI, installers,
// Bridge onboarding, and query surfaces resolve the same registry instead of
// re-declaring profile strings, aliases, or phase policy.
package setupcontract

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Canonical setup profiles are the single description of the host posture a
// caller wants. Installers, Bridge onboarding, and the CLI all name one of
// these instead of coordinating environment/resource/scenario flags and
// skipping phases by hand. Explicit selectors supplied alongside a profile
// still win for their own field, while profile-owned phase policy (such as
// skipping repository generated-package builds) remains in force.
const (
	ProfileDevelopment = "development"
	ProfileProduction  = "production"
	ProfileMinimal     = "minimal"

	EnvironmentDevelopment = ProfileDevelopment
	EnvironmentProduction  = ProfileProduction
	EnvironmentMinimal     = ProfileMinimal

	// OnboardingNone suppresses the onboarding handoff for a connected node
	// profile that has no operator configuration UI to run.
	OnboardingNone = "none"

	// SelectionSchemaVersion is the current setup/v1 Selection schema version.
	SelectionSchemaVersion = "v1"
)

// FullToolFloor covers source operations, Go generators and the Node builds
// that invoke pnpm directly. It also applies when no profile was chosen.
func FullToolFloor() []string { return []string{"git", "go", "node", "pnpm"} }

// Profile describes one canonical setup posture. Fields with empty strings
// mean "leave the existing default/selector alone". BootstrapTools is the
// explicit toolchain floor setup must materialize before any requirement can
// run; it is never inferred by individual callers.
type Profile struct {
	Name                  string   `json:"name"`
	Aliases               []string `json:"aliases,omitempty"`
	Description           string   `json:"description"`
	Environment           string   `json:"environment"`
	Resources             string   `json:"resources,omitempty"`
	Scenarios             string   `json:"scenarios,omitempty"`
	Onboarding            string   `json:"onboarding,omitempty"`
	BootstrapTools        []string `json:"bootstrap_tools"`
	SkipGeneratedPackages bool     `json:"skip_generated_packages"`
	SkipScenarioCLIs      bool     `json:"skip_scenario_clis"`
	SkipResourceArtifacts bool     `json:"skip_resource_artifacts"`
}

var profiles = map[string]Profile{
	ProfileDevelopment: {
		Name:           ProfileDevelopment,
		Description:    "Full local development host: development environment, default workload selection, and repository generation.",
		Environment:    EnvironmentDevelopment,
		BootstrapTools: FullToolFloor(),
	},
	ProfileProduction: {
		Name:           ProfileProduction,
		Description:    "Managed production host: production environment and selected workloads.",
		Environment:    EnvironmentProduction,
		BootstrapTools: FullToolFloor(),
	},
	ProfileMinimal: {
		Name:                  ProfileMinimal,
		Description:           "Low-resource connected node: minimal environment, no resources/scenarios or managed-service artifacts, no generated-package or scenario-CLI builds, no onboarding UI, and no Go toolchain requirement.",
		Environment:           EnvironmentMinimal,
		Resources:             "none",
		Scenarios:             "none",
		Onboarding:            OnboardingNone,
		BootstrapTools:        []string{"git"},
		SkipGeneratedPackages: true,
		SkipScenarioCLIs:      true,
		SkipResourceArtifacts: true,
	},
}

// aliases keeps operator-facing names on the same canonical profiles instead
// of inventing parallel behaviors.
var aliases = map[string]string{
	"presence":           ProfileMinimal,
	"bridge-node":        ProfileMinimal,
	"managed-connection": ProfileMinimal,
}

// ValidateSelectionVersion requires the current setup/v1 Selection schema
// version. Callers must name the contract they produced; silently accepting an
// unnamed selection makes version negotiation impossible.
func ValidateSelectionVersion(version string) error {
	version = strings.TrimSpace(version)
	if version != SelectionSchemaVersion {
		return fmt.Errorf("unsupported setup selection schema version %q; supported version is %q", version, SelectionSchemaVersion)
	}
	return nil
}

// Resolve returns the canonical profile for an operator-facing name. Empty
// input is not a profile; callers should check for it before calling.
func Resolve(name string) (Profile, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return Profile{}, fmt.Errorf("setup profile is required")
	}
	if canonical, ok := aliases[key]; ok {
		key = canonical
	}
	profile, ok := profiles[key]
	if !ok {
		return Profile{}, fmt.Errorf("unknown setup profile %q (supported: %s)", name, strings.Join(Names(), ", "))
	}
	profile.BootstrapTools = append([]string(nil), profile.BootstrapTools...)
	return profile, nil
}

// ResolveAccount narrows a full source profile to the installed account's
// source and toolchain. Preparing a source installation does not authorize
// host convergence, generated outputs, app activation or a second onboarding.
func ResolveAccount(name string) (Profile, error) {
	profile, err := Resolve(name)
	if err != nil {
		return Profile{}, err
	}
	switch profile.Name {
	case ProfileProduction, ProfileDevelopment:
	default:
		return Profile{}, fmt.Errorf("account setup requires development or production, got %q", name)
	}
	profile.Description = "Check the installed " + profile.Name + " source and required tools for this account."
	profile.Resources, profile.Scenarios, profile.Onboarding = "none", "none", OnboardingNone
	profile.SkipGeneratedPackages, profile.SkipScenarioCLIs = true, true
	return profile, nil
}

// AccountSetupArgs is the complete installed CLI call after ResolveAccount.
// Older releases must reject the unknown subcommand, never fall back to host setup.
func AccountSetupArgs(profile string) []string {
	return []string{"setup", "account", "--profile", profile}
}

// Names returns the canonical setup profile names in stable order.
func Names() []string {
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// AliasNames returns the accepted profile alias names in stable order.
func AliasNames() []string {
	names := make([]string, 0, len(aliases))
	for alias := range aliases {
		names = append(names, alias)
	}
	sort.Strings(names)
	return names
}

// All returns the canonical setup profiles in stable name order, including
// each profile's accepted aliases so query surfaces need not restate them.
func All() []Profile {
	names := Names()
	aliasesByProfile := make(map[string][]string, len(names))
	for alias, canonical := range aliases {
		aliasesByProfile[canonical] = append(aliasesByProfile[canonical], alias)
	}
	result := make([]Profile, 0, len(names))
	for _, name := range names {
		profile := profiles[name]
		profile.BootstrapTools = append([]string(nil), profile.BootstrapTools...)
		profileAliases := aliasesByProfile[name]
		sort.Strings(profileAliases)
		profile.Aliases = append([]string(nil), profileAliases...)
		result = append(result, profile)
	}
	return result
}

// Environments returns the supported setup environment names in stable order.
func Environments() []string {
	return []string{EnvironmentDevelopment, EnvironmentProduction, EnvironmentMinimal}
}

// ValidEnvironment reports whether name is a supported setup environment.
func ValidEnvironment(name string) bool {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, candidate := range Environments() {
		if key == candidate {
			return true
		}
	}
	return false
}

// FlagDescription builds the canonical flag description from the profile
// registry so new profiles or aliases do not require editing CLI help by hand.
func FlagDescription() string {
	aliases := AliasNames()
	description := fmt.Sprintf("Canonical setup profile (%s)", strings.Join(Names(), "|"))
	if len(aliases) > 0 {
		description += "; aliases: " + strings.Join(aliases, ", ")
	}
	return description
}

// HelpLines renders the aligned profile help block from the registry.
func HelpLines() []string {
	lines := []string{"Profiles:"}
	aliases := AliasNames()
	for _, profile := range All() {
		lines = append(lines, fmt.Sprintf("  --profile %-11s %s", profile.Name, profile.Description))
	}
	if len(aliases) > 0 {
		lines = append(lines, fmt.Sprintf("  %-21s aliases: %s", "", strings.Join(aliases, ", ")))
	}
	return lines
}

// RenderProfiles writes the machine- or human-readable profile query surface.
// Callers can discover the host posture before choosing it.
func RenderProfiles(stdout io.Writer, asJSON bool) error {
	list := All()
	if asJSON {
		payload := struct {
			Version  string    `json:"version"`
			Profiles []Profile `json:"profiles"`
		}{Version: "v1", Profiles: list}
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal setup profiles: %w", err)
		}
		_, err = fmt.Fprintln(stdout, string(encoded))
		return err
	}
	for _, profile := range list {
		line := profile.Name + "\t" + profile.Description
		if len(profile.Aliases) > 0 {
			line += "\taliases: " + strings.Join(profile.Aliases, ", ")
		}
		if _, err := fmt.Fprintln(stdout, line); err != nil {
			return err
		}
	}
	return nil
}
