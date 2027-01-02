package desktopupdate

import (
	"encoding/json"
	"errors"
	"strings"

	"golang.org/x/mod/semver"
)

// Distribution is the release-facing projection of a pinned monetization
// manifest. The zero value represents the explicit absence of a declaration.
type Distribution struct {
	Version             int    `json:"version"`
	BundleKey           string `json:"bundle_key"`
	AppKey              string `json:"app_key"`
	RequiresEntitlement bool   `json:"requires_entitlement"`
}

func (d Distribution) valid() bool {
	if d == (Distribution{}) {
		return true
	}
	return d.Version == 2 && validKey(d.BundleKey) && validKey(d.AppKey)
}

func validKey(key string) bool {
	return key != "" && len(key) <= 256 && !strings.ContainsAny(key, "/\\?# \r\n\t\x00")
}

// PinnedDistribution accepts only the canonical projection produced by the
// build owner. A missing, partial or ambiguous declaration cannot silently
// become a free package.
func PinnedDistribution(raw string) (Distribution, error) {
	if raw == "null" {
		return Distribution{}, nil
	}
	var d Distribution
	if len(raw) <= 1024 && json.Unmarshal([]byte(raw), &d) == nil && d.Version == 2 && d.valid() {
		encoded, err := json.Marshal(d)
		if err == nil && raw == string(encoded) {
			return d, nil
		}
	}
	return Distribution{}, errors.New("missing or ambiguous desktop distribution declaration")
}

// Electron consumes full three-part semantic versions. x/mod allows bare
// major and major.minor tags as shorthand, which are not installer versions.
func ValidVersion(version string) bool {
	core, _, _ := strings.Cut(version, "-")
	core, _, _ = strings.Cut(core, "+")
	return len(version) <= 128 && strings.Count(core, ".") == 2 && semver.IsValid("v"+version)
}

// NewerVersion compares prerelease components numerically and ignores build
// metadata. Rollback is a separate release operation.
func NewerVersion(next, previous string) bool {
	return ValidVersion(next) && ValidVersion(previous) && semver.Compare("v"+next, "v"+previous) > 0
}
