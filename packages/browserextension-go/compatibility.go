package browserextension

import (
	"fmt"
	"strings"
)

const (
	CompatibilityCompatible        = "compatible"
	CompatibilityUpdateRecommended = "update_recommended"
	CompatibilityUpdateRequired    = "update_required"
)

// CompatibilityRequirement declares what the current server requires.
type CompatibilityRequirement struct {
	MinVersion           string
	RecommendedVersion   string
	ProtocolVersions     []string
	RequiredCapabilities []string
}

// InstalledExtension is the handshake state reported by an installed copy.
type InstalledExtension struct {
	Version          string
	ProtocolVersions []string
	Capabilities     []string
}

// CompatibilityAssessment is the deterministic result of comparing an
// installed extension to a server requirement. It never authorizes browser
// access; it only explains whether the extension contract is usable.
type CompatibilityAssessment struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// Assess compares the installed extension with a server requirement. Missing
// protocol versions mean protocol 1 because early protocol-v1 copies did not
// report them.
func Assess(requirement CompatibilityRequirement, installed InstalledExtension) (CompatibilityAssessment, error) {
	if err := ValidateVersion(installed.Version); err != nil {
		return CompatibilityAssessment{}, fmt.Errorf("installed version: %w", err)
	}
	protocols := requirement.ProtocolVersions
	if len(protocols) == 0 {
		protocols = []string{ProtocolVersion1}
	}
	installedProtocols := installed.ProtocolVersions
	if len(installedProtocols) == 0 {
		installedProtocols = []string{ProtocolVersion1}
	}
	if !overlaps(protocols, installedProtocols) {
		return CompatibilityAssessment{Status: CompatibilityUpdateRequired, Reason: "no shared bridge protocol"}, nil
	}
	if requirement.MinVersion != "" {
		cmp, err := CompareVersions(installed.Version, requirement.MinVersion)
		if err != nil {
			return CompatibilityAssessment{}, fmt.Errorf("minimum version: %w", err)
		}
		if cmp < 0 {
			return CompatibilityAssessment{Status: CompatibilityUpdateRequired, Reason: "installed version is below the minimum supported version"}, nil
		}
	}
	missing := missingValues(requirement.RequiredCapabilities, installed.Capabilities)
	if len(missing) > 0 {
		return CompatibilityAssessment{Status: CompatibilityUpdateRequired, Reason: "missing capabilities: " + strings.Join(missing, ", ")}, nil
	}
	if requirement.RecommendedVersion != "" {
		cmp, err := CompareVersions(installed.Version, requirement.RecommendedVersion)
		if err != nil {
			return CompatibilityAssessment{}, fmt.Errorf("recommended version: %w", err)
		}
		if cmp < 0 {
			return CompatibilityAssessment{Status: CompatibilityUpdateRecommended, Reason: "a newer extension version is available"}, nil
		}
	}
	return CompatibilityAssessment{Status: CompatibilityCompatible}, nil
}

func overlaps(left, right []string) bool {
	wanted := make(map[string]struct{}, len(left))
	for _, value := range left {
		wanted[value] = struct{}{}
	}
	for _, value := range right {
		if _, ok := wanted[value]; ok {
			return true
		}
	}
	return false
}

func missingValues(required, actual []string) []string {
	present := make(map[string]struct{}, len(actual))
	for _, value := range actual {
		present[value] = struct{}{}
	}
	var missing []string
	for _, value := range required {
		if _, ok := present[value]; !ok {
			missing = append(missing, value)
		}
	}
	return missing
}
