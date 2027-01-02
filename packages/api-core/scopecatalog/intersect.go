package scopecatalog

import "strings"

// IntersectScopes returns the entries of requested that ceiling covers under the
// shared scope grammar. It is the one attenuation primitive: a middleware or a
// minting boundary that narrows a caller's scopes by a verified ceiling must use
// it instead of re-implementing the rule. Order and duplicates of requested are
// preserved; an entry that is blank or not covered by the ceiling is dropped, so
// a narrower held scope can never become a wider required one.
//
// The mirror-image rule for a three-way ceiling (owner ∩ profile ∩ request) is
// the same primitive applied repeatedly; callers compose it, they do not fork it.
func IntersectScopes(ceiling, requested []string) []string {
	if len(requested) == 0 {
		return nil
	}
	narrowed := make([]string, 0, len(requested))
	for _, scope := range requested {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			continue
		}
		if Resolve(ceiling, scope) {
			narrowed = append(narrowed, scope)
		}
	}
	if len(narrowed) == 0 {
		return nil
	}
	return narrowed
}

// Attenuate computes the one-way attenuation of account, profile, and request
// scopes: the returned set is covered by every non-nil layer. A nil input means
// that layer did not narrow (an explicit empty slice grants nothing). It uses
// the full capability grammar (MatchCapability) and de-duplicates. It is the one
// canonical implementation of the three-layer ceiling; a run-minting boundary
// must call it rather than re-deriving the rule, so attenuation cannot diverge
// from what the shared registry means.
func Attenuate(account, profile, requested []string) []string {
	candidates := requested
	if candidates == nil {
		candidates = profile
	}
	if candidates == nil {
		candidates = account
	}
	if candidates == nil {
		return []string{}
	}
	result := make([]string, 0, len(candidates))
	seen := map[string]struct{}{}
	for _, scope := range candidates {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			continue
		}
		if account != nil && !MatchCapability(account, scope) {
			continue
		}
		if profile != nil && !MatchCapability(profile, scope) {
			continue
		}
		if requested != nil && !MatchCapability(requested, scope) {
			continue
		}
		if _, ok := seen[scope]; !ok {
			seen[scope] = struct{}{}
			result = append(result, scope)
		}
	}
	return result
}
