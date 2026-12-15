package routing

import (
	"context"
	"fmt"
	"sort"
	"strings"

	aisearch "github.com/vrooli/ai-go/search"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/shared"
)

const routeTypoPolicyOneEditUnique = "one_edit_unique"

const (
	selectorLegCrossEncoder = "cross_encoder"
	selectorLegLLM          = "llm"
	selectorLegLexical      = "lexical"
)

func truncateForErr(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > 120 {
		return value[:120] + "…"
	}
	return value
}

// ProviderProfile is the registry-derived input used by the routing ladder.
// The router never embeds provider-specific knowledge; identity, type, group,
// description, and declarative route facets are the complete scoring input.
type ProviderProfile struct {
	ProviderID         string
	Type               string
	Group              string
	Description        string
	AnswerSpaces       []string
	Intents            []string
	PositiveExamples   []string
	Exclusions         []string
	OmittedProviderIDs []string
	identityTokens     []string
	searchTokens       []string
	exclusionTokens    [][]string
}

// eligibleProviders belongs to one automatic query after scope, quality and
// demotion filtering. Selection, parts and recovery share the same candidates.
// Keep compilation lazy so an exact match needs no fleet-wide tokenization.
type eligibleProviders struct {
	descriptors []*registryv1.ProviderDescriptor
	compiled    []ProviderProfile
}

func (pool *eligibleProviders) profiles() []ProviderProfile {
	if pool.compiled == nil {
		pool.compiled = buildProfiles(pool.descriptors)
	}
	return pool.compiled
}

func buildProfiles(active []*registryv1.ProviderDescriptor) []ProviderProfile {
	out := make([]ProviderProfile, 0, len(active))
	for _, provider := range active {
		if provider.GetEndpoint() == nil {
			continue
		}
		facets := provider.GetRoutingProfile()
		profile := ProviderProfile{
			ProviderID: provider.GetProviderId(), Type: provider.GetType(),
			Group: provider.GetProviderGroup(), Description: provider.GetDescription(),
			AnswerSpaces: facets.GetAnswerSpaces(), Intents: facets.GetIntents(),
			PositiveExamples: facets.GetPositiveExamples(), Exclusions: facets.GetExclusions(),
		}.Normalized()
		if profile.ProviderID == "" || profile.Type == "" {
			continue
		}
		profile.identityTokens = routeWordTokens(profile.ProviderID)
		profile.searchTokens = routeWordTokens(providerProfileText(profile))
		profile.exclusionTokens = routePhraseTokens(profile.Exclusions)
		out = append(out, profile)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ProviderID < out[j].ProviderID })
	return out
}

func routePhraseTokens(phrases []string) [][]string {
	if len(phrases) == 0 {
		return nil
	}
	tokens := make([][]string, 0, len(phrases))
	for _, phrase := range phrases {
		if normalized := routeWordTokens(phrase); len(normalized) > 0 {
			tokens = append(tokens, normalized)
		}
	}
	return tokens
}

func exactProviderDescriptorIdentityMatch(query string, active []*registryv1.ProviderDescriptor) (*registryv1.ProviderDescriptor, bool) {
	queryTokens := routeWordTokens(query)
	var match *registryv1.ProviderDescriptor
	var words [8]string
	idTokens := words[:0]
	for _, provider := range active {
		if provider == nil || provider.GetEndpoint() == nil || strings.TrimSpace(provider.GetType()) == "" {
			continue
		}
		idTokens = appendRouteWords(idTokens[:0], provider.GetProviderId())
		if len(idTokens) == 0 || (len(idTokens) == 1 && len([]rune(idTokens[0])) < 6) || tokenSequenceIndex(queryTokens, idTokens) < 0 {
			continue
		}
		// A named identity can skip semantic work, but it must not bypass a
		// provider's explicit negative routing evidence. Abort the shortcut
		// rather than ignoring this identity and accidentally selecting a
		// colliding descriptor; the ordinary selector handles the request.
		if descriptorExcludes(provider, queryTokens) {
			return nil, false
		}
		if match != nil {
			return nil, false
		}
		match = provider
	}
	return match, match != nil
}

// ProviderProfilesForFleet is the shared projection from Search Hub's
// authoritative registry descriptors to the exact profiles used by routing.
// Fleet snapshots and live query shortlists must not drift in which identity,
// routing facets, or inactive providers they include.
func ProviderProfilesForFleet(descriptors []*registryv1.ProviderDescriptor) []ProviderProfile {
	return buildProfiles(descriptors)
}

// Normalized projects a raw descriptor or change-feed row to the same
// scoring inputs. Derived tokens belong to the previous representation.
func (p ProviderProfile) Normalized() ProviderProfile {
	return ProviderProfile{
		ProviderID: strings.TrimSpace(p.ProviderID), Type: strings.TrimSpace(p.Type),
		Group: strings.TrimSpace(p.Group), Description: strings.TrimSpace(p.Description),
		AnswerSpaces: cleanRouteValues(p.AnswerSpaces), Intents: cleanRouteValues(p.Intents),
		PositiveExamples: cleanRouteValues(p.PositiveExamples), Exclusions: cleanRouteValues(p.Exclusions),
	}
}

func cleanRouteValues(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// lexicalProviderShortlist is intentionally model-free. Provider identity is
// part of the scored text so two otherwise similar descriptions remain
// distinguishable, and stable id ordering makes a fallback reproducible.
func lexicalProviderShortlist(query string, profiles []ProviderProfile, limit int) []ProviderProfile {
	if limit <= 0 || limit > len(profiles) {
		limit = len(profiles)
	}
	scored, _ := scoreProviderProfiles(query, profiles)
	return profilesFromScores(scored, limit)
}

func positiveScoredProfiles(ranked []ProviderProfile, scores map[string]float64, limit int) []ProviderProfile {
	positive := make([]ProviderProfile, 0, len(ranked))
	for _, profile := range ranked {
		if scores[profile.ProviderID] > 0 {
			positive = append(positive, profile)
		}
	}
	if limit > 0 && len(positive) > limit {
		positive = positive[:limit]
	}
	return positive
}

func filterRoutingProfileExclusions(query string, profiles []ProviderProfile) ([]ProviderProfile, int) {
	queryTokens := routeWordTokens(query)
	filtered := make([]ProviderProfile, 0, len(profiles))
	excluded := 0
	for _, profile := range profiles {
		if routingProfileExcludesTokens(queryTokens, profile) {
			excluded++
			continue
		}
		filtered = append(filtered, profile)
	}
	return filtered, excluded
}

func descriptorExcludes(provider *registryv1.ProviderDescriptor, queryTokens []string) bool {
	return routingProfileExcludesTokens(queryTokens, ProviderProfile{Exclusions: provider.GetRoutingProfile().GetExclusions()})
}

// selectExternal applies the same automatic eligibility checks to both
// opt-in paths. Avoid reading evaluation evidence until an external call is
// needed. If the eligible set does not fit, spend slots only on unambiguous
// positive matches. Provider ID ordering alone cannot justify a paid call.
func (r *Router) selectExternal(ctx context.Context, query string, external []*registryv1.ProviderDescriptor, remaining int) ([]*registryv1.ProviderDescriptor, bool, []string) {
	if remaining <= 0 {
		return nil, true, []string{"external providers withheld: automatic fan-out width exhausted"}
	}
	candidates, notes := r.filterAutomatic(ctx, external)
	candidates, demotions := r.filterDemoted(candidates)
	notes = append(notes, demotions...)
	eligible := candidates[:0]
	var tokens []string
	for _, candidate := range candidates {
		if len(candidate.GetRoutingProfile().GetExclusions()) > 0 {
			if tokens == nil {
				tokens = routeWordTokens(query)
			}
			if descriptorExcludes(candidate, tokens) {
				continue
			}
		}
		eligible = append(eligible, candidate)
	}
	if excluded := len(candidates) - len(eligible); excluded > 0 {
		notes = append(notes, fmt.Sprintf("withheld %d external provider(s) by routing profile exclusion", excluded))
	}
	if len(eligible) <= remaining {
		return eligible, false, notes
	}
	profiles := buildProfiles(eligible)
	ranked, scores, _ := routeProviderShortlist(query, profiles, len(profiles), "")
	positive := positiveScoredProfiles(ranked, scores, len(profiles))
	limit := min(remaining, len(positive))
	for scoredCutoffSplitsTie(positive, scores, limit) {
		limit--
	}
	profiles = positive[:limit]
	notes = append(notes, fmt.Sprintf("external fan-out limited to %d supported provider(s) within %d remaining slots", len(profiles), remaining))
	return providersByID(eligible, profileIDs(profiles)), true, notes
}

// scoredCutoffSplitsTie reports when a bounded lexical window would discard
// eligible owners whose positive evidence equals the last admitted owner.
// Stable ID ordering is useful for reproducible output, but it does not prove
// that one tied owner is more relevant than another.
func scoredCutoffSplitsTie(ranked []ProviderProfile, scores map[string]float64, limit int) bool {
	if limit <= 0 || limit >= len(ranked) {
		return false
	}
	cutoff := scores[ranked[limit-1].ProviderID]
	if cutoff <= 0 {
		return false
	}
	for _, profile := range ranked[limit:] {
		if scores[profile.ProviderID] == cutoff {
			return true
		}
		if scores[profile.ProviderID] < cutoff {
			break
		}
	}
	return false
}

func routeProviderShortlist(query string, profiles []ProviderProfile, limit int, typoPolicy string) ([]ProviderProfile, map[string]float64, bool) {
	if typoPolicy == routeTypoPolicyOneEditUnique {
		return boundedTypoProviderShortlist(query, profiles, limit)
	}
	scored, scores := scoreProviderProfiles(query, profiles)
	return profilesFromScores(scored, limit), scores, false
}

// fuseProviderRankings combines the semantic ordering with the named lexical
// fallback using reciprocal rank fusion. The provider description index is
// intentionally allowed to disagree with lexical evidence: a provider that
// both signals select receives the strongest score, while an exact lexical
// owner is not discarded merely because a dense model is uncertain about a
// short query. This is generic evidence fusion, not a provider-specific rule.
func fuseProviderRankings(primary, secondary []ProviderProfile) []ProviderProfile {
	const rrfK = 60.0
	type rankedProfile struct {
		profile ProviderProfile
		score   float64
		order   int
	}
	byID := make(map[string]rankedProfile, len(primary)+len(secondary))
	for rank, profile := range primary {
		byID[profile.ProviderID] = rankedProfile{profile: profile, score: 1 / (rrfK + float64(rank+1)), order: rank}
	}
	for rank, profile := range secondary {
		item, ok := byID[profile.ProviderID]
		if !ok {
			item = rankedProfile{profile: profile, order: len(primary) + rank}
		}
		item.score += 1 / (rrfK + float64(rank+1))
		byID[profile.ProviderID] = item
	}
	result := make([]rankedProfile, 0, len(byID))
	for _, item := range byID {
		result = append(result, item)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].score == result[j].score {
			if result[i].order == result[j].order {
				return result[i].profile.ProviderID < result[j].profile.ProviderID
			}
			return result[i].order < result[j].order
		}
		return result[i].score > result[j].score
	})
	out := make([]ProviderProfile, 0, len(result))
	for _, item := range result {
		out = append(out, item.profile)
	}
	return out
}

// boundedProviderEvidenceUnion keeps the selector's dense and lexical top
// windows available to the cross-encoder. The dense index still ranks every
// eligible provider before this function is called; this boundary only limits
// the expensive cross-provider judging step. A dense model is useful for
// paraphrase, while exact identifiers and declaration words are often the
// strongest signal for implementation queries. Dropping either window before
// the cross-encoder makes that signal unrecoverable.
func boundedProviderEvidenceUnion(semantic, lexical []ProviderProfile, width int) []ProviderProfile {
	if width <= 0 {
		width = embeddedFactors.MaxFanoutWidth
	}
	if len(semantic) > width {
		semantic = semantic[:width]
	}
	if len(lexical) > width {
		lexical = lexical[:width]
	}
	return fuseProviderRankings(semantic, lexical)
}

// guardedSemanticProviderSelection treats the lexical shortlist as a safety
// floor for a semantic experiment. A dense candidate may replace one lexical
// leaf only when it is within the bounded fan-out window of both the all-leaf
// semantic ranking and the cross-encoder choices. When no replacement is admissible,
// the cross-encoder order of the lexical floor is retained and omitted lexical
// leaves are appended in lexical order. This makes the guarded arm equivalent
// to the incumbent whenever semantic evidence is not strong enough, instead
// of silently replacing a judged order with raw lexical order. The policy is
// generic and operates only on registry-derived rankings; it does not encode
// provider knowledge.
func guardedSemanticProviderSelection(query string, picked, semantic, lexical []ProviderProfile, width int, rerankScores map[string]float64) []ProviderProfile {
	if width <= 0 {
		width = embeddedFactors.MaxFanoutWidth
	}
	if len(lexical) > width {
		lexical = lexical[:width]
	}
	if len(lexical) == 0 {
		return append([]ProviderProfile(nil), picked...)
	}
	lexicalIDs := make(map[string]struct{}, len(lexical))
	semanticRank := make(map[string]int, len(semantic))
	for rank, profile := range semantic {
		semanticRank[profile.ProviderID] = rank
	}
	for _, profile := range lexical {
		lexicalIDs[profile.ProviderID] = struct{}{}
	}
	const (
		maxSemanticRank = 1
		maxPickedRank   = 2
	)
	var replacement *ProviderProfile
	for rank, profile := range picked {
		if rank >= maxPickedRank {
			break
		}
		if _, alreadyCovered := lexicalIDs[profile.ProviderID]; alreadyCovered {
			continue
		}
		if denseRank, ok := semanticRank[profile.ProviderID]; ok && denseRank < maxSemanticRank {
			if !semanticCandidateBeatsLexicalFloor(query, profile, lexical, rerankScores) {
				continue
			}
			candidate := profile
			replacement = &candidate
			break
		}
	}
	ordered := make([]ProviderProfile, 0, len(lexical))
	seen := make(map[string]struct{}, len(lexical))
	for _, profile := range picked {
		if replacement != nil && profile.ProviderID == replacement.ProviderID {
			ordered = append(ordered, profile)
			seen[profile.ProviderID] = struct{}{}
			continue
		}
		if _, ok := lexicalIDs[profile.ProviderID]; !ok {
			continue
		}
		if _, alreadyAdded := seen[profile.ProviderID]; alreadyAdded {
			continue
		}
		if len(ordered) >= width {
			break
		}
		ordered = append(ordered, profile)
		seen[profile.ProviderID] = struct{}{}
	}
	for _, profile := range lexical {
		if len(ordered) >= width {
			break
		}
		if _, ok := seen[profile.ProviderID]; ok {
			continue
		}
		ordered = append(ordered, profile)
		seen[profile.ProviderID] = struct{}{}
	}
	return ordered
}

// semanticCandidateBeatsLexicalFloor makes the replacement gate evidence
// based rather than rank based alone. The cross-encoder scores every provider
// candidate pointwise, so a semantic candidate must score strictly above the
// complete lexical safety floor before it can displace any lexical leaf. The
// candidate must also be at least as lexically compatible as the weakest
// floor member. This prevents a semantically attractive but lexically
// unrelated provider (for example a memory corpus for a documentation query)
// from displacing a concrete lexical signal. The relative floor is query-sized
// rather than an absolute term-count threshold, so short and long queries share
// the same policy.
// A nil score map preserves the deterministic in-process test seam for
// rerankers that only return an ordering; production rerankers always provide
// the map through rerankProviderCandidates.
func semanticCandidateBeatsLexicalFloor(query string, candidate ProviderProfile, lexical []ProviderProfile, rerankScores map[string]float64) bool {
	if routingProfileExcludesTokens(routeWordTokens(query), candidate) {
		return false
	}
	if len(rerankScores) == 0 {
		return lexicalCompatibilityWithFloor(query, candidate, lexical)
	}
	candidateScore, ok := rerankScores[candidate.ProviderID]
	if !ok {
		return false
	}
	for _, profile := range lexical {
		if score, ok := rerankScores[profile.ProviderID]; !ok || candidateScore <= score {
			return false
		}
	}
	return lexicalCompatibilityWithFloor(query, candidate, lexical)
}

func lexicalCompatibilityWithFloor(query string, candidate ProviderProfile, lexical []ProviderProfile) bool {
	if strings.TrimSpace(query) == "" || len(lexical) == 0 {
		return true
	}
	floorScore := lexicalDescriptionScore(query, lexical[len(lexical)-1])
	candidateScore := lexicalDescriptionScore(query, candidate)
	if candidateScore >= floorScore {
		return true
	}
	// A one-term lexical deficit can still be a useful semantic discovery, but
	// only when it agrees with a corpus type already represented by the safety
	// floor. This keeps a cross-type semantic jump from erasing an exact code,
	// document, command, or record signal while allowing a better leaf within
	// the same broad corpus family to enter the bounded fan-out.
	if candidateScore+1 < floorScore || strings.TrimSpace(candidate.Type) == "" {
		return false
	}
	for _, profile := range lexical {
		if strings.EqualFold(strings.TrimSpace(candidate.Type), strings.TrimSpace(profile.Type)) {
			return true
		}
	}
	return false
}

func providerCandidates(profiles []ProviderProfile) []*routingv1.SearchHit {
	candidates := make([]*routingv1.SearchHit, 0, len(profiles))
	for _, profile := range profiles {
		candidates = append(candidates, &routingv1.SearchHit{
			Id:      profile.ProviderID,
			Type:    profile.Type,
			Title:   profile.Group,
			Path:    profile.ProviderID,
			Snippet: profile.Description,
		})
	}
	return candidates
}

const (
	routingTraceTopK          = 6
	routingTraceMaxCandidates = routingTraceTopK * 2
)

func topProviderIDs(profiles []ProviderProfile, limit int) []string {
	if limit <= 0 || len(profiles) <= limit {
		return profileIDs(profiles)
	}
	return profileIDs(profiles[:limit])
}

func buildRoutingTraceCandidates(query string, semantic, lexical, union, picked, selected []ProviderProfile, denseScores map[string]float64, rerankScores map[string]float64) []*sharedv1.ProviderRoutingEvidence {
	denseRanks := make(map[string]int, len(semantic))
	for rank, profile := range semantic {
		denseRanks[profile.ProviderID] = rank + 1
	}
	_, lexicalScoreMap := scoreProviderProfiles(query, lexical)
	lexicalRanks := make(map[string]int, len(lexical))
	lexicalScores := make(map[string]float64, len(lexical))
	for rank, profile := range lexical {
		lexicalRanks[profile.ProviderID] = rank + 1
		lexicalScores[profile.ProviderID] = lexicalScoreMap[profile.ProviderID]
	}
	unionIDs := make(map[string]struct{}, len(union))
	for _, profile := range union {
		unionIDs[profile.ProviderID] = struct{}{}
	}
	crossRanks := make(map[string]int, len(picked))
	for rank, profile := range picked {
		crossRanks[profile.ProviderID] = rank + 1
	}
	selectedIDs := make(map[string]struct{}, len(selected))
	for _, profile := range selected {
		selectedIDs[profile.ProviderID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(union)+len(semantic)+len(lexical))
	ordered := make([]ProviderProfile, 0, len(union)+len(semantic)+len(lexical))
	for _, profiles := range [][]ProviderProfile{union, semantic, lexical} {
		for _, profile := range profiles {
			if _, ok := seen[profile.ProviderID]; ok {
				continue
			}
			seen[profile.ProviderID] = struct{}{}
			ordered = append(ordered, profile)
		}
	}
	if len(ordered) > routingTraceMaxCandidates {
		ordered = ordered[:routingTraceMaxCandidates]
	}
	evidence := make([]*sharedv1.ProviderRoutingEvidence, 0, len(ordered))
	for _, profile := range ordered {
		item := &sharedv1.ProviderRoutingEvidence{
			ProviderId:        profile.ProviderID,
			DenseRank:         int32(denseRanks[profile.ProviderID]),
			DenseScore:        denseScores[profile.ProviderID],
			LexicalRank:       int32(lexicalRanks[profile.ProviderID]),
			LexicalScore:      lexicalScores[profile.ProviderID],
			InEvidenceUnion:   hasProviderID(unionIDs, profile.ProviderID),
			CrossEncoderRank:  int32(crossRanks[profile.ProviderID]),
			CrossEncoderScore: rerankScores[profile.ProviderID],
			Selected:          hasProviderID(selectedIDs, profile.ProviderID),
		}
		evidence = append(evidence, item)
	}
	return evidence
}

func hasProviderID(ids map[string]struct{}, id string) bool {
	_, ok := ids[id]
	return ok
}

func rerankProviderCandidates(ctx context.Context, query string, profiles []ProviderProfile, reranker Reranker) ([]ProviderProfile, string, map[string]float64, error) {
	if reranker == nil {
		return nil, "", nil, fmt.Errorf("cross-encoder unavailable")
	}
	// The shared chain owns availability caching and alternate-leg selection.
	// A required probe here would bypass that cache and might retry the same
	// failed model on the preferred path.
	if err := ctx.Err(); err != nil {
		return nil, "", nil, err
	}
	ranked, active, err := runReranker(ctx, reranker, query, providerCandidates(profiles), rerankPolicy{preference: aisearch.RerankPreferenceCrossEncoderPreferred})
	if err != nil {
		return nil, "", nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, "", nil, err
	}
	ordered := orderProviderProfiles(ranked, profiles)
	if len(ordered) == 0 {
		return nil, "", nil, fmt.Errorf("provider reranker returned no provider choice")
	}
	leg := normalizeSelectorLeg(active, selectorLegCrossEncoder)
	return ordered, leg, rerankScoresByProviderID(ranked), nil
}

func rerankScoresByProviderID(ranked []*routingv1.SearchHit) map[string]float64 {
	scores := make(map[string]float64, len(ranked))
	for _, hit := range ranked {
		if hit == nil || strings.TrimSpace(hit.GetId()) == "" {
			continue
		}
		scores[hit.GetId()] = hit.GetRerankScore()
	}
	return scores
}

func orderProviderProfiles(ranked []*routingv1.SearchHit, profiles []ProviderProfile) []ProviderProfile {
	byID := make(map[string]ProviderProfile, len(profiles))
	for _, profile := range profiles {
		byID[profile.ProviderID] = profile
	}
	ordered := make([]ProviderProfile, 0, len(ranked))
	for _, hit := range ranked {
		if hit == nil {
			continue
		}
		if profile, ok := byID[hit.GetId()]; ok {
			ordered = append(ordered, profile)
		}
	}
	return ordered
}

func normalizeSelectorLeg(name, fallback string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasPrefix(name, "cross"):
		return selectorLegCrossEncoder
	case strings.HasPrefix(name, "llm"):
		return selectorLegLLM
	default:
		return fallback
	}
}

func queryLooksWebShaped(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	for _, projectTerm := range []string{"project", "repository", "repo", "code", "configuration", "config", "scenario", "cli", "api", "retry logic", "where is", "which command"} {
		if strings.Contains(q, projectTerm) {
			return false
		}
	}
	for _, externalTerm := range []string{"latest", "newest", "current", "version", "release", "releases", "feature", "features", "current events", "vendor", "product", "news", "what changed"} {
		if strings.Contains(q, externalTerm) {
			return true
		}
	}
	return false
}
