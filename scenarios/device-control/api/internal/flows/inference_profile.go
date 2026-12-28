package flows

import (
	"fmt"
	"strings"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

// Gateway inference profiles are the caller's locality and cost stance. They
// do not select a concrete provider or model: ai-gateway resolves candidates
// and enforces privacy, consent and spend policy against the requested profile.
const (
	InferenceProfileLocalOnly    = "local-only"
	InferenceProfileLocalFirst   = "local-first"
	InferenceProfileCheapFirst   = "cheap-first"
	InferenceProfileQualityFirst = "quality-first"
)

// InferenceProfileOption is one supported gateway profile value.
type InferenceProfileOption struct {
	Value       string `json:"value"`
	Description string `json:"description"`
}

// InferenceProfiles returns the supported caller-local profile vocabulary.
func InferenceProfiles() []InferenceProfileOption {
	return []InferenceProfileOption{
		{InferenceProfileLocalOnly, "Only local inference routes are admitted; confidential device state never leaves the host."},
		{InferenceProfileLocalFirst, "Prefer local routes and allow an authorized remote fallback when local inference is unavailable."},
		{InferenceProfileCheapFirst, "Prefer the cheapest admitted route, ranking local providers ahead of remote providers."},
		{InferenceProfileQualityFirst, "Prefer the highest-quality admitted route; remote routes still require gateway privacy and consent authority."},
	}
}

// NormalizeInferenceProfile trims and validates the profile vocabulary.
// Empty selects the conservative local-only default.
func NormalizeInferenceProfile(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return InferenceProfileLocalOnly, nil
	}
	for _, option := range InferenceProfiles() {
		if option.Value == value {
			return value, nil
		}
	}
	return "", fmt.Errorf("inference_profile must be local-only, local-first, cheap-first, or quality-first")
}

// InferenceProfileProto maps a normalized profile to the gateway request enum.
func InferenceProfileProto(value string) sharedv1.Profile {
	switch value {
	case InferenceProfileLocalFirst:
		return sharedv1.Profile_PROFILE_LOCAL_FIRST
	case InferenceProfileCheapFirst:
		return sharedv1.Profile_PROFILE_CHEAP_FIRST
	case InferenceProfileQualityFirst:
		return sharedv1.Profile_PROFILE_QUALITY_FIRST
	default:
		return sharedv1.Profile_PROFILE_LOCAL_ONLY
	}
}
