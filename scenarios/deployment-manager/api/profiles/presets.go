package profiles

import (
	"errors"
	"regexp"
)

// CloudStagingProfile is the identity referenced by the existing compute
// policy. Creating it makes no reservation and grants no purchase authority.
const CloudStagingProfile = "web-console/staging"

var scenarioID = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,127}$")

// StartProfile selects an isolated, repeatable starting point. Settings on a
// previously used profile survive a retry or a second browser opening setup.
func StartProfile(app, name, preset string) (*Profile, error) {
	if !scenarioID.MatchString(app) {
		return nil, errors.New("choose an app from the directory")
	}
	p := &Profile{ID: "profile-" + app + "-" + preset, Scenario: app, Name: name, Version: 1}
	target := preset
	shops := []string{}
	switch preset {
	case "cloud", CloudStagingProfile:
		target = "cloud"
		if preset == CloudStagingProfile {
			if app != "web-console" {
				return nil, errors.New("this staging profile belongs to Web Console")
			}
			p.ID = CloudStagingProfile
		}
		p.Tiers = []any{4}
	case "plugin":
		// Plugin packages have no numbered infrastructure tier.
		p.Tiers = []any{}
		shops = []string{"dir"}
	case "desktop":
		p.Tiers = []any{TierDesktop}
		shops = []string{"website"}
	default:
		return nil, errors.New("unknown deployment preset")
	}
	p.Settings = map[string]any{"delivery_target": target, "opening_shops": shops}
	ApplyDefaults(p)
	return p, nil
}
