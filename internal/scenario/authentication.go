package scenario

import (
	"errors"
	"fmt"
	"strings"
)

var supportedAuthenticationModes = map[string]struct{}{
	"personal_local": {}, "local_multi_user": {}, "remote_vrooli": {}, "shared_provider": {},
}

const (
	// authenticationProfileVersion is the newest authentication profile
	// format this release reads.
	authenticationProfileVersion = 1

	authenticationProfileNone                  = "none"
	authenticationProfileLocalReadOnly         = "local_read_only"
	authenticationProfileCloudflareAccess      = "cloudflare_access"
	authenticationProfileScenarioAuthenticator = "scenario_authenticator"
	authenticationProfileHybrid                = "hybrid"
)

// Validate checks the manifest-level authentication contract. Deployment
// identifiers may be placeholders because the lifecycle resolves them from
// the operator environment, but a gated profile must declare both identifiers
// and its owning control plane.
func (profile AuthenticationProfile) Validate() error {
	name := strings.ToLower(strings.TrimSpace(profile.Profile))
	switch name {
	case authenticationProfileNone, authenticationProfileLocalReadOnly,
		authenticationProfileCloudflareAccess, authenticationProfileScenarioAuthenticator,
		authenticationProfileHybrid:
	default:
		return fmt.Errorf("authentication profile %q is unsupported", profile.Profile)
	}
	if profile.Version < 0 || profile.Version > authenticationProfileVersion {
		return fmt.Errorf("authentication profile version %d is unsupported", profile.Version)
	}
	if mode := strings.TrimSpace(profile.DefaultMode); mode != "" {
		if _, ok := supportedAuthenticationModes[mode]; !ok {
			return fmt.Errorf("authentication default_mode %q is unsupported", mode)
		}
	}
	seenModes := map[string]struct{}{}
	for _, mode := range profile.SupportedModes {
		mode = strings.TrimSpace(mode)
		if _, ok := supportedAuthenticationModes[mode]; !ok {
			return fmt.Errorf("authentication supported_mode %q is unsupported", mode)
		}
		if _, exists := seenModes[mode]; exists {
			return fmt.Errorf("authentication supported_modes contains duplicate %q", mode)
		}
		seenModes[mode] = struct{}{}
	}
	if profile.DefaultMode != "" && len(profile.SupportedModes) > 0 {
		if _, ok := seenModes[strings.TrimSpace(profile.DefaultMode)]; !ok {
			return fmt.Errorf("authentication default_mode %q is not in supported_modes", profile.DefaultMode)
		}
	}
	if signIn := strings.TrimSpace(profile.HumanSignIn); signIn != "" && signIn != "optional" && signIn != "required" && signIn != "disabled" {
		return fmt.Errorf("authentication human_sign_in %q is unsupported", profile.HumanSignIn)
	}
	if provider := strings.TrimSpace(profile.Provider); provider != "" && provider != "scenario-authenticator" && provider != "cloudflare-access" && provider != "landing-page-business-suite" {
		return fmt.Errorf("authentication provider %q is unsupported", profile.Provider)
	}
	for _, route := range append(append([]string{}, profile.PublicRoutes...), profile.ProtectedRoutes...) {
		if err := validateAuthenticationRoute(route); err != nil {
			return err
		}
	}
	for _, capability := range profile.Capabilities {
		if err := validateAuthenticationCapability(capability); err != nil {
			return err
		}
	}
	if profile.Entitlement != nil {
		if strings.TrimSpace(profile.Entitlement.Provider) == "" {
			return errors.New("authentication entitlement.provider is required")
		}
		for _, required := range profile.Entitlement.RequiredFor {
			if strings.TrimSpace(required) == "" || strings.ContainsAny(required, "\n\r") {
				return fmt.Errorf("authentication entitlement.required_for contains an unsafe value")
			}
		}
	}
	if profile.RequiresAuthenticator && name != authenticationProfileScenarioAuthenticator && name != authenticationProfileHybrid {
		return fmt.Errorf("authentication requires_authenticator is incompatible with profile %q", name)
	}
	if policy := strings.TrimSpace(profile.PolicyMode); policy != "" && policy != "identity_allow" && policy != "operator_managed" {
		return fmt.Errorf("authentication policy_mode %q is unsupported", profile.PolicyMode)
	}
	if path := strings.TrimSpace(profile.PublicAssetPath); path != "" && path != "/public" {
		return fmt.Errorf("authentication public_asset_path must be /public")
	}
	if name == authenticationProfileCloudflareAccess || name == authenticationProfileHybrid {
		if strings.TrimSpace(profile.TeamDomain) == "" || strings.TrimSpace(profile.Audience) == "" {
			return fmt.Errorf("authentication profile %q requires team_domain and audience", name)
		}
		if strings.TrimSpace(profile.Owner) == "" {
			return fmt.Errorf("authentication profile %q requires owner", name)
		}
	}
	return nil
}

// RuntimeEnvironment translates a validated manifest profile into the
// provider-neutral environment consumed by standard API servers. The caller
// supplies the merged operator/runtime environment so manifest placeholders
// remain configuration-only and never require a secret in service.json.
func (profile AuthenticationProfile) RuntimeEnvironment(environment map[string]string) (map[string]string, error) {
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	name := strings.ToLower(strings.TrimSpace(profile.Profile))
	result := make(map[string]string)
	mode := strings.TrimSpace(environment["VROOLI_AUTH_MODE"])
	if mode == "" {
		mode = strings.TrimSpace(profile.DefaultMode)
	}
	if mode != "" {
		if _, ok := supportedAuthenticationModes[mode]; !ok {
			return nil, fmt.Errorf("authentication mode %q is unsupported", mode)
		}
		result["VROOLI_AUTH_MODE"] = mode
	}
	useScenario := name == authenticationProfileScenarioAuthenticator || name == authenticationProfileHybrid
	useCloudflare := name == authenticationProfileCloudflareAccess
	if name == authenticationProfileHybrid {
		switch mode {
		case "personal_local":
			useScenario, useCloudflare = false, false
		case "local_multi_user", "remote_vrooli":
			useScenario, useCloudflare = true, false
		case "shared_provider":
			useScenario, useCloudflare = true, true
		case "":
			useScenario, useCloudflare = true, true
		}
	}
	if name == authenticationProfileScenarioAuthenticator && mode == "personal_local" {
		useScenario = false
	}
	providers := make([]string, 0, 2)
	if useCloudflare {
		providers = append(providers, authenticationProfileCloudflareAccess)
	}
	if useScenario {
		providers = append(providers, authenticationProfileScenarioAuthenticator)
	}
	if len(providers) > 0 {
		result["VROOLI_AUTH_PROVIDERS"] = strings.Join(providers, ",")
	}
	if useScenario {
		audience := strings.TrimSpace(profile.ScenarioAudience)
		if audience == "" && name == authenticationProfileScenarioAuthenticator {
			audience = strings.TrimSpace(profile.Audience)
		}
		if audience == "" {
			return nil, fmt.Errorf("authentication profile %q requires scenario_audience or audience", name)
		}
		result["VROOLI_AUTH_SCENARIO_AUDIENCE"] = audience
	}
	if useScenario && strings.TrimSpace(profile.Provider) == "scenario-authenticator" {
		result["VROOLI_AUTH_SCENARIO_ISSUER"] = "scenario-authenticator"
	}

	if useCloudflare {
		teamDomain, err := ExpandTemplate(profile.TeamDomain, environment)
		if err != nil {
			return nil, fmt.Errorf("authentication team_domain: %w", err)
		}
		audience, err := ExpandTemplate(profile.Audience, environment)
		if err != nil {
			return nil, fmt.Errorf("authentication audience: %w", err)
		}
		if strings.TrimSpace(teamDomain) == "" || strings.TrimSpace(audience) == "" {
			return nil, fmt.Errorf("authentication profile %q resolved empty team_domain or audience", name)
		}
		result["VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN"] = teamDomain
		result["VROOLI_CLOUDFLARE_ACCESS_AUDIENCE"] = audience
		result["VROOLI_CLOUDFLARE_ACCESS_REQUIRE_USER"] = "true"
	}
	if recovery := strings.TrimSpace(profile.RecoveryURL); recovery != "" {
		resolved, err := ExpandTemplate(recovery, environment)
		if err != nil {
			return nil, fmt.Errorf("authentication recovery_url: %w", err)
		}
		result["VROOLI_AUTH_RECOVERY_URL"] = resolved
	}
	return result, nil
}

func validateAuthenticationRoute(route string) error {
	route = strings.TrimSpace(route)
	if route == "" || !strings.HasPrefix(route, "/") || strings.ContainsAny(route, "\n\r") || strings.Contains(route, "//") || strings.Contains(route, "..") {
		return fmt.Errorf("authentication route %q is unsafe", route)
	}
	return nil
}

func validateAuthenticationCapability(capability AuthenticationCapability) error {
	id := strings.TrimSpace(capability.ID)
	parts := strings.Split(id, ":")
	if len(parts) != 2 || parts[0] == "" || (parts[1] != "read" && parts[1] != "write" && parts[1] != "destructive") {
		return fmt.Errorf("authentication capability %q must be <scenario>:<read|write|destructive>", capability.ID)
	}
	if strings.TrimSpace(capability.Effect) != parts[1] {
		return fmt.Errorf("authentication capability %q effect must match its id", capability.ID)
	}
	if !validAuthenticationNamespace(parts[0]) {
		return fmt.Errorf("authentication capability %q has an unsafe namespace", capability.ID)
	}
	return nil
}

func validAuthenticationNamespace(namespace string) bool {
	if namespace == "" || namespace[0] == '-' || namespace[len(namespace)-1] == '-' {
		return false
	}
	previousHyphen := false
	for _, char := range namespace {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			previousHyphen = false
		case char == '-':
			if previousHyphen {
				return false
			}
			previousHyphen = true
		default:
			return false
		}
	}
	return true
}
