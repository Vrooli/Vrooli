package routing

import (
	"context"
	"slices"
	"strings"
	"time"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/shared"
)

const registryOrigin = "search-hub.registry"

// Only accept a complete ownership question with a literal registry key.
// A bare identifier may be a request for content. Never strip qualifiers.
type ownershipKey struct {
	literal             string
	groupOnly, leafOnly bool
}

func parseOwnership(query string) ownershipKey {
	fields := strings.Fields(strings.TrimSuffix(query, "?"))
	if len(fields) < 3 {
		return ownershipKey{}
	}
	key := fields[len(fields)-1]
	switch strings.ToLower(strings.Join(fields[:len(fields)-1], " ")) {
	case "who owns", "which scenario owns":
		return ownershipKey{literal: key}
	case "who owns group", "who owns the provider group":
		return ownershipKey{literal: key, groupOnly: true}
	case "who owns provider":
		return ownershipKey{literal: key, leafOnly: true}
	}
	return ownershipKey{}
}

// Match static keys before reading evaluation histories. Eligibility still
// runs on each matching descriptor and can veto the local result.
func (r *Router) lookupOwnership(ctx context.Context, req *routingv1.QueryRequest, query string, active, providers []*registryv1.ProviderDescriptor, strategy string, start, ready time.Time) (*routingv1.QueryResponse, error) {
	key := parseOwnership(query)
	if key.literal == "" {
		return nil, nil
	}
	// Check ambiguity across the full active catalog before narrowing to
	// callable leaves. A withheld leaf can still shadow a group or origin.
	owner, sources := registeredOwner(query, key, active)
	if owner == "" {
		return nil, nil
	}
	sources = slices.DeleteFunc(sources, func(source *registryv1.ProviderDescriptor) bool {
		return !slices.ContainsFunc(providers, func(p *registryv1.ProviderDescriptor) bool {
			return p.GetProviderId() == source.GetProviderId()
		})
	})
	if len(sources) == 0 {
		return nil, nil
	}
	eligible, quality := r.filterAutomatic(ctx, sources)
	eligible, demotion := r.filterDemoted(eligible)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !isRoutingEvaluation(ctx) {
		strategy = ""
	}
	planned := r.deps.Now()
	var resp *routingv1.QueryResponse
	if len(eligible) > 0 {
		resp = ownershipResponse(req, query, key.literal, owner, strategy)
	} else {
		// A different corpus cannot establish this registry fact. Keep the
		// eligibility decision terminal even when external escalation is enabled.
		const reason = "registry_owner_unavailable"
		resp = &routingv1.QueryResponse{Degraded: true, RoutingDegradeReason: reason, SelectorLeg: selectorLegLexical}
		states := newQueryPartStates(query, nil, nil)
		states[0].reason = reason
		resp.QueryParts = queryPartEvidence(resp, states)
		if req.GetExplain() {
			resp.RoutingExplanation = append(quality, demotion...)
		}
		if strategy != "" {
			resp.RoutingTrace = &sharedv1.RoutingTrace{StrategyName: strategy, IndexStatus: "not_used", SelectionReason: reason, ReturnedEvidence: returnedEvidenceState(nil, true)}
		}
	}
	assembled := r.deps.Now()
	resp.LatencyMs = assembled.Sub(start).Milliseconds()
	if r.deps.Recorder != nil && r.allowProviderTelemetry(sources) {
		sample := buildSample(query, nil, resp)
		sample.ProviderResults = nil
		sample.RoutingMode = telemetryMode(ctx, req, false)
		sample.EligibleProviderCount = len(eligible)
		sample.ResolverLatencyMs = ready.Sub(start).Milliseconds()
		r.recordSample(ctx, sample, QueryTiming{Setup: ready.Sub(start), Plan: planned.Sub(ready), Assemble: assembled.Sub(planned)}, assembled)
	}
	return resp, nil
}

// ProviderGroup is the registered owning scenario. The HTTP target alone
// cannot prove ownership. A group and a leaf with the same key must agree.
func registeredOwner(query string, key ownershipKey, active []*registryv1.ProviderDescriptor) (string, []*registryv1.ProviderDescriptor) {
	var owner string
	var sources []*registryv1.ProviderDescriptor
	tokens := routeWordTokens(query)
	for _, p := range active {
		if p.GetProviderId() == registryOrigin {
			return "", nil
		}
		if (key.groupOnly || p.GetProviderId() != key.literal) && (key.leafOnly || p.GetProviderGroup() != key.literal) {
			continue
		}
		group := p.GetProviderGroup()
		if group == "" || (owner != "" && owner != group) || p.GetEndpoint() == nil || routingProfileExcludesTokens(tokens, ProviderProfile{exclusionTokens: routePhraseTokens(p.GetRoutingProfile().GetExclusions())}) {
			return "", nil
		}
		owner = group
		sources = append(sources, p)
	}
	return owner, sources
}

// Attribute the lookup to the local registry. No owner corpus was queried.
func ownershipResponse(req *routingv1.QueryRequest, query, key, owner, evalStrategy string) *routingv1.QueryResponse {
	hit := &routingv1.SearchHit{ProviderId: registryOrigin, ProviderGroup: "search-hub", Type: "provider_descriptor", Id: key, Title: "Registered owner of " + key + ": " + owner, Snippet: "Readiness and permissions unchecked.", Score: 1}
	groups := []*routingv1.ProviderResultGroup{{ProviderId: registryOrigin, Count: 1, Hits: []*routingv1.SearchHit{hit}}}
	resp := &routingv1.QueryResponse{Groups: groups, CorporaSearched: []string{registryOrigin}, OrderedBy: "score", SelectorLeg: selectorLegLexical}
	states := newQueryPartStates(query, nil, nil)
	states[0].attempted = true
	states[0].providers[registryOrigin] = struct{}{}
	recordQueryPartHits(states[0], groups, routingv1.SearchHitReference_RETRIEVAL_SOURCE_USER_QUERY)
	resp.QueryParts = queryPartEvidence(resp, states)
	if req.GetExplain() {
		resp.RoutingExplanation = []string{"Exact registry ownership match. No provider or model calls."}
	}
	if evalStrategy != "" {
		resp.RoutingTrace = &sharedv1.RoutingTrace{StrategyName: evalStrategy, IndexStatus: "not_used", SelectionReason: "exact_registry_owner", ReturnedEvidence: returnedEvidenceState(groups, false)}
	}
	return resp
}
