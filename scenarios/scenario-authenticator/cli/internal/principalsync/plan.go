package principalsync

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/api-core/serviceprincipal"
)

// DefaultIssuerProfile is the existing profile whose issuers a new profile gets
// when the operator names none: the operator who may issue Agent Manager's
// principal is the operator who may issue the rest.
const DefaultIssuerProfile = "agent-manager"

// ProfileChange is one profile the apply would add or change.
type ProfileChange struct {
	Name    string
	Kind    string // "added" or "changed"
	Before  *serviceprincipal.Profile
	After   serviceprincipal.Profile
	Sources []string
}

// Plan is what the declarations ask of scenario-authenticator's configuration.
type Plan struct {
	// Audiences are the resource audiences the apply would register.
	Audiences []Audience
	// Profiles are the profiles the apply would add or change.
	Profiles []ProfileChange
	// Unchanged are declared principals the configuration already matches.
	Unchanged []string
	// Unmanaged are configured profiles no scenario declares; the apply keeps them.
	Unmanaged []string
	// Issuers are the issuers a new profile receives.
	Issuers []string

	newAudiences string
	newProfiles  string
}

// Changed reports whether the apply would change the configuration.
func (p Plan) Changed() bool { return len(p.Audiences) > 0 || len(p.Profiles) > 0 }

// BuildPlan works out what the declarations add to cfg. issuers are the issuers
// a new profile receives; empty means the DefaultIssuerProfile's.
func BuildPlan(cfg *Config, declared []Declared, issuers []string) (Plan, error) {
	plan := Plan{}
	if len(issuers) == 0 {
		for _, p := range cfg.Profiles {
			if p.Name == DefaultIssuerProfile {
				issuers = p.Issuers
			}
		}
	}
	plan.Issuers = slices.Clone(issuers)

	audiences := slices.Clone(cfg.Audiences)
	registered := func(resource string) (string, bool) {
		for _, a := range audiences {
			if a.Resource == resource {
				return a.Audience, true
			}
		}
		return "", false
	}
	profiles := slices.Clone(cfg.Profiles)
	declaredNames := map[string]bool{}

	for _, d := range declared {
		declaredNames[d.Name] = true
		who := d.Name + " (" + strings.Join(d.Sources, ", ") + ")"
		if audience, ok := registered(d.Resource); ok {
			if audience != d.Audience {
				return Plan{}, fmt.Errorf("%s declares audience %s for resource %s, which is registered as %s", who, d.Audience, d.Resource, audience)
			}
		} else {
			audiences = append(audiences, Audience{Resource: d.Resource, Audience: d.Audience})
			plan.Audiences = append(plan.Audiences, Audience{Resource: d.Resource, Audience: d.Audience})
		}
		want := serviceprincipal.Profile{Name: d.Name, Resource: d.Resource, Scopes: slices.Clone(d.Scopes)}
		index := slices.IndexFunc(profiles, func(p serviceprincipal.Profile) bool { return p.Name == d.Name })
		if index < 0 {
			if len(issuers) == 0 {
				return Plan{}, fmt.Errorf("%s is new and the configuration has no %s profile to take issuers from; pass --issuer", who, DefaultIssuerProfile)
			}
			want.Issuers = slices.Clone(issuers)
			profiles = append(profiles, want)
			plan.Profiles = append(plan.Profiles, ProfileChange{Name: d.Name, Kind: "added", After: want, Sources: d.Sources})
			continue
		}
		current := profiles[index]
		if current.Resource == d.Resource && sameScopes(current.Scopes, d.Scopes) {
			plan.Unchanged = append(plan.Unchanged, d.Name)
			continue
		}
		// The issuers of an existing profile are the operator's and stay.
		want.Issuers = slices.Clone(current.Issuers)
		before := current
		profiles[index] = want
		plan.Profiles = append(plan.Profiles, ProfileChange{Name: d.Name, Kind: "changed", Before: &before, After: want, Sources: d.Sources})
	}
	for _, p := range cfg.Profiles {
		if !declaredNames[p.Name] {
			plan.Unmanaged = append(plan.Unmanaged, p.Name)
		}
	}
	var err error
	plan.newAudiences = formatAudiences(audiences)
	if plan.newProfiles, err = formatProfiles(profiles); err != nil {
		return Plan{}, err
	}
	// The result must still be a valid configuration; the authenticator refuses
	// to start on one that is not.
	if _, err := serviceprincipal.ParseProfiles(plan.newProfiles); err != nil {
		return Plan{}, fmt.Errorf("the declarations would produce an invalid configuration: %w", err)
	}
	// Settings the declarations do not change keep their text exactly.
	if len(plan.Audiences) == 0 {
		plan.newAudiences = cfg.rawAudiences
	}
	if len(plan.Profiles) == 0 {
		plan.newProfiles = cfg.rawProfiles
	}
	return plan, nil
}
