package setup

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/onboardinghandoff"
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
)

// Profile describes one canonical setup posture. Fields with empty strings
// mean "leave the existing default/selector alone". BootstrapTools is the
// explicit toolchain floor setup must materialize before any requirement can
// run; it is never inferred by individual callers.
type Profile struct {
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	Environment           string   `json:"environment"`
	Resources             string   `json:"resources,omitempty"`
	Scenarios             string   `json:"scenarios,omitempty"`
	Onboarding            string   `json:"onboarding,omitempty"`
	BootstrapTools        []string `json:"bootstrap_tools"`
	SkipGeneratedPackages bool     `json:"skip_generated_packages"`
	SkipScenarioCLIs      bool     `json:"skip_scenario_clis"`
}

var setupProfiles = map[string]Profile{
	ProfileDevelopment: {
		Name:           ProfileDevelopment,
		Description:    "Full local development host: development environment, default workload selection, and repository generation.",
		Environment:    "development",
		BootstrapTools: []string{"git", "go"},
	},
	ProfileProduction: {
		Name:           ProfileProduction,
		Description:    "Managed production host: production environment and selected workloads.",
		Environment:    "production",
		BootstrapTools: []string{"git", "go"},
	},
	ProfileMinimal: {
		Name:                  ProfileMinimal,
		Description:           "Low-resource connected node: minimal environment, no resources/scenarios, no generated-package or scenario-CLI builds, no onboarding UI, and no Go toolchain requirement.",
		Environment:           "minimal",
		Resources:             setupNone,
		Scenarios:             setupNone,
		Onboarding:            string(onboardinghandoff.ModeNone),
		BootstrapTools:        []string{"git"},
		SkipGeneratedPackages: true,
		SkipScenarioCLIs:      true,
	},
}

// setupProfileAliases keeps legacy/operator-facing names on the same canonical
// profiles instead of inventing parallel behaviors.
var setupProfileAliases = map[string]string{
	"presence":           ProfileMinimal,
	"bridge-node":        ProfileMinimal,
	"managed-connection": ProfileMinimal,
}

// ResolveProfile returns the canonical profile for an operator-facing name.
// Empty input is not a profile; callers should check for it before calling.
func ResolveProfile(name string) (Profile, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return Profile{}, fmt.Errorf("setup profile is required")
	}
	if canonical, ok := setupProfileAliases[key]; ok {
		key = canonical
	}
	profile, ok := setupProfiles[key]
	if !ok {
		names := make([]string, 0, len(setupProfiles))
		for candidate := range setupProfiles {
			names = append(names, candidate)
		}
		sort.Strings(names)
		return Profile{}, fmt.Errorf("unknown setup profile %q (supported: %s)", name, strings.Join(names, ", "))
	}
	profile.BootstrapTools = append([]string(nil), profile.BootstrapTools...)
	return profile, nil
}

// Profiles returns the canonical setup profiles in stable name order.
func Profiles() []Profile {
	names := make([]string, 0, len(setupProfiles))
	for name := range setupProfiles {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]Profile, 0, len(names))
	for _, name := range names {
		profile := setupProfiles[name]
		profile.BootstrapTools = append([]string(nil), profile.BootstrapTools...)
		result = append(result, profile)
	}
	return result
}

// applyProfile resolves opts.Profile and fills only unset selection fields.
// Explicit flags remain authoritative for the fields they name.
func applyProfile(opts *Options) error {
	if strings.TrimSpace(opts.Profile) == "" {
		return nil
	}
	profile, err := ResolveProfile(opts.Profile)
	if err != nil {
		return err
	}
	opts.profile = &profile
	opts.Profile = profile.Name
	if strings.TrimSpace(opts.Environment) == "" {
		opts.Environment = profile.Environment
	}
	if profile.Resources != "" && strings.TrimSpace(opts.Resources) == "" {
		opts.Resources = profile.Resources
	}
	if profile.Scenarios != "" && strings.TrimSpace(opts.Scenarios) == "" {
		opts.Scenarios = profile.Scenarios
	}
	if profile.Onboarding != "" && opts.Onboarding == "" {
		opts.Onboarding = onboardinghandoff.Mode(profile.Onboarding)
	}
	return nil
}

func (o Options) bootstrapTools() []string {
	if o.profile != nil {
		return append([]string(nil), o.profile.BootstrapTools...)
	}
	return []string{"git", "go"}
}

func (o Options) skipGeneratedPackages() bool {
	return o.profile != nil && o.profile.SkipGeneratedPackages
}

func (o Options) skipScenarioCLIs() bool {
	return o.profile != nil && o.profile.SkipScenarioCLIs
}

// renderSetupProfiles is the machine- and human-readable query surface for
// setup profiles. Callers can discover the host posture before choosing it.
func renderSetupProfiles(opts Options, stdout io.Writer) error {
	profiles := Profiles()
	if opts.JSON {
		payload := struct {
			Version  string    `json:"version"`
			Profiles []Profile `json:"profiles"`
		}{Version: "v1", Profiles: profiles}
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal setup profiles: %w", err)
		}
		_, err = fmt.Fprintln(stdout, string(encoded))
		return err
	}
	for _, profile := range profiles {
		_, _ = fmt.Fprintf(stdout, "%s\t%s\n", profile.Name, profile.Description)
	}
	return nil
}
