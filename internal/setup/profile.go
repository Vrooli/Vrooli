package setup

import (
	"fmt"
	"io"
	"strings"

	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/packages/setup-contract"
)

// Canonical setup profiles are defined once in packages/setup-contract so the
// control-plane CLI, installers, and Bridge onboarding share one registry.
// Explicit selectors supplied alongside a profile still win for their own
// field, while profile-owned phase policy remains in force.
const (
	ProfileDevelopment = setupcontract.ProfileDevelopment
	ProfileProduction  = setupcontract.ProfileProduction
	ProfileMinimal     = setupcontract.ProfileMinimal

	EnvironmentDevelopment = setupcontract.EnvironmentDevelopment
	EnvironmentProduction  = setupcontract.EnvironmentProduction
	EnvironmentMinimal     = setupcontract.EnvironmentMinimal
)

// Profile describes one canonical setup posture.
type Profile = setupcontract.Profile

// ResolveProfile returns the canonical profile for an operator-facing name.
func ResolveProfile(name string) (Profile, error) {
	return setupcontract.Resolve(name)
}

// ResolveAccount returns the account-only profile for an operator-facing name.
// Account profiles never select workloads, onboarding, or generated/scenario CLI work.
func ResolveAccount(name string) (Profile, error) {
	return setupcontract.ResolveAccount(name)
}

// ProfileNames returns the canonical setup profile names in stable order.
func ProfileNames() []string { return setupcontract.Names() }

// ProfileAliasNames returns the accepted profile alias names in stable order.
func ProfileAliasNames() []string { return setupcontract.AliasNames() }

// Profiles returns the canonical setup profiles in stable name order, including
// each profile's accepted aliases so query surfaces need not restate them.
func Profiles() []Profile { return setupcontract.All() }

// ProfileFlagDescription builds the canonical flag description from the profile
// registry so new profiles or aliases do not require editing CLI help by hand.
func ProfileFlagDescription() string { return setupcontract.FlagDescription() }

// ProfileHelpLines renders the aligned profile help block from the registry.
func ProfileHelpLines() []string { return setupcontract.HelpLines() }

// EnvironmentNames returns the supported setup environment names in stable order.
func EnvironmentNames() []string { return setupcontract.Environments() }

// ValidEnvironment reports whether name is a supported setup environment.
func ValidEnvironment(name string) bool { return setupcontract.ValidEnvironment(name) }

// applyProfile resolves opts.Profile and fills only unset selection fields.
// Explicit flags remain authoritative for the fields they name.
func applyProfile(opts *Options) error {
	if strings.TrimSpace(opts.Profile) == "" {
		return nil
	}
	resolve := ResolveProfile
	if opts.Subcommand == "account" {
		resolve = ResolveAccount
	}
	profile, err := resolve(opts.Profile)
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
	return setupcontract.FullToolFloor()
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
	if err := setupcontract.RenderProfiles(stdout, opts.JSON); err != nil {
		return fmt.Errorf("render setup profiles: %w", err)
	}
	return nil
}
