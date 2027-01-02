package onboard

import (
	"fmt"
	"strings"

	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

// defaultMachinePolicyByProfile maps each canonical setup profile to its
// Bridge machine policy. Setup profile names and aliases resolve through the
// shared registry, so adding an alias there does not require a Bridge table
// edit. Presets that are Bridge policy names rather than setup profiles carry
// their explicit setup posture in policyOnlyPresets.
var defaultMachinePolicyByProfile = map[string]string{
	setupcontract.ProfileDevelopment: "development-runner",
	setupcontract.ProfileProduction:  "production-runtime",
	setupcontract.ProfileMinimal:     "managed-connection",
}

// presetMachinePolicyOverrides selects a policy that differs from the setup
// profile's default policy.
var presetMachinePolicyOverrides = map[string]string{
	"presence": "presence",
}

var policyOnlyPresets = map[string]struct {
	setupProfile  string
	machinePolicy string
}{
	"rental":             {setupcontract.ProfileMinimal, "presence"},
	presetRentalApps:     {setupcontract.ProfileMinimal, "presence"},
	"deployment-target":  {setupcontract.ProfileProduction, "deployment-target"},
	"production-runtime": {setupcontract.ProfileProduction, "production-runtime"},
	"development-runner": {setupcontract.ProfileDevelopment, "development-runner"},
	"custom":             {setupcontract.ProfileDevelopment, "custom"},
}

// presetRentalApps is for a rented computer that joined and did not get its
// apps: it has its files, so only the apps are sent.
const presetRentalApps = "rental-apps"

// presetPackages are the apps a preset's computer is sent finished.
var presetPackages = map[string][]string{
	"rental":         {"system-monitor"},
	presetRentalApps: {"system-monitor"},
}

func resolveSetupPreset(name string) (profile string, machinePolicy string, ok bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return "", "", false
	}
	if resolved, err := setupcontract.Resolve(key); err == nil {
		policy := presetMachinePolicyOverrides[key]
		if policy == "" {
			policy = defaultMachinePolicyByProfile[resolved.Name]
		}
		return resolved.Name, policy, policy != ""
	}
	if policyOnly, exists := policyOnlyPresets[key]; exists {
		return policyOnly.setupProfile, policyOnly.machinePolicy, true
	}
	return "", "", false
}

func knownSetupPreset(name string) bool {
	_, _, ok := resolveSetupPreset(name)
	return ok
}

// JoinOnlyPreset says the preset installs what a node needs to be joined and
// nothing that could apply a selection there.
func JoinOnlyPreset(name string) bool {
	profile, _ := profileForSetupPreset(name)
	return profile == setupcontract.ProfileMinimal
}

func profileForSetupPreset(name string) (string, bool) {
	profile, _, ok := resolveSetupPreset(name)
	return profile, ok
}

// MachinePolicyForSetupPreset maps an onboarding setup preset to the durable
// machine policy that carries its scenario/scope defaults.
func MachinePolicyForSetupPreset(name string) (string, error) {
	_, policy, ok := resolveSetupPreset(name)
	if !ok {
		return "", fmt.Errorf("setup_preset: unknown named preset %q", name)
	}
	return policy, nil
}
