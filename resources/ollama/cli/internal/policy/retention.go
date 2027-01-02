package policy

import (
	"fmt"
	"sort"
	"strings"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
)

// Retention separates the models disk eviction must keep from the ones it may
// evict when idle. A role's primary model is required while it has been used
// within ColdAfter; after that it becomes eviction-eligible and is re-pulled
// on demand. Every pinned model is always required. Fallbacks and models no
// role names are eviction-eligible immediately (subject to the idle window);
// the fenced owner operation (`models evict`) and storage-manager's idle
// window decide whether one actually goes.
type Retention struct {
	// Pinned keeps models that are not a role primary (for example a fallback
	// an operator wants local regardless of use).
	Pinned []string `json:"pinned"`
	// ColdAfter demotes a role primary from required to eviction-eligible once
	// its last request or pull is older than this. Empty keeps every role
	// primary required indefinitely.
	ColdAfter string `json:"cold_after,omitempty"`
	Rationale string `json:"rationale,omitempty"`
}

// ColdAfterDuration parses ColdAfter. An empty value means role primaries are
// required indefinitely.
func (r Retention) ColdAfterDuration() (time.Duration, error) {
	raw := strings.TrimSpace(r.ColdAfter)
	if raw == "" {
		return 0, nil
	}
	age, err := coreRetention.ParseAge(raw)
	if err != nil {
		return 0, fmt.Errorf("retention.cold_after: %w", err)
	}
	if age <= 0 {
		return 0, fmt.Errorf("retention.cold_after must be positive")
	}
	return age, nil
}

// RequiredModels maps every model the static policy declares required to why.
// It does not apply Retention.ColdAfter; callers that have usage evidence use
// it to demote a cold role primary.
func (p Policy) RequiredModels() map[string]string {
	out := map[string]string{}
	roles := make([]string, 0, len(p.Roles))
	for name := range p.Roles {
		roles = append(roles, name)
	}
	sort.Strings(roles)
	for _, name := range roles {
		model := strings.TrimSpace(p.Roles[name].Model)
		if model == "" {
			continue
		}
		if prior, ok := out[model]; ok {
			out[model] = prior + ", " + name
		} else {
			out[model] = "primary model of role " + name
		}
	}
	for _, model := range p.Retention.Pinned {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		if prior, ok := out[model]; ok {
			out[model] = prior + "; pinned by retention.pinned"
		} else {
			out[model] = "pinned by retention.pinned"
		}
	}
	return out
}

func (r Retention) validate(p Policy) []error {
	var errs []error
	for _, model := range r.Pinned {
		if _, ok := p.Models[strings.TrimSpace(model)]; !ok {
			errs = append(errs, fmt.Errorf("retention.pinned model %q is not in models", model))
		}
	}
	if _, err := r.ColdAfterDuration(); err != nil {
		errs = append(errs, err)
	}
	return errs
}
