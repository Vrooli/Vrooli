package routing

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	aisearch "github.com/vrooli/ai-go/search"
)

// DescriptionIndexResult describes the routing index decision. Omitted is
// intentionally explicit: operators can see which providers were not sent to
// the classifier when the bounded shortlist is active.
type DescriptionIndexResult struct {
	Available bool
	Reason    string
	Total     int
	Returned  int
	Omitted   []string
	Dropped   []string
	// Scores is the dense score for each retained provider id. It is diagnostic
	// metadata only; provider selection still consumes the ordered shortlist.
	Scores map[string]float64
}

// ProviderDescriptionIndex turns registered natural-language descriptions into
// a bounded classifier input. It is deliberately a read-only routing aid: the
// registry remains the source of truth and this index is rebuilt when a
// descriptor's identity or description changes.
type ProviderDescriptionIndex interface {
	Shortlist(ctx context.Context, request ProviderDescriptionQuery, profiles []ProviderProfile) ([]ProviderProfile, DescriptionIndexResult)
}

// ProviderDescriptionAttribution contains source-owned rights and quality
// evidence references. Digests bind the referenced bytes; the router never
// infers or manufactures these values from the query or provider registry.
type ProviderDescriptionAttribution struct {
	CallerID              string
	RightsEvidenceURI     string
	RightsEvidenceSHA256  string
	QualityEvidenceURI    string
	QualityEvidenceSHA256 string
}

// ProviderDescriptionIdentity is resolved by the owning caller/runtime
// composition. Tenant, operation, experiment arm, recipe, and evidence must
// come from trusted server state, not user query fields.
type ProviderDescriptionIdentity struct {
	OperationID           string
	TenantID              string
	ArmID                 string
	RecipeID              string
	RightsReceiptURI      string
	QualityEvidenceURI    string
	QualityEvidenceSHA256 string
}

// ProviderDescriptionQuery is the complete caller contract passed to a
// semantic provider-description index. Keeping identity and query together
// prevents an adapter from silently dropping tenant, rights, or quality
// attribution while forwarding the text.
type ProviderDescriptionQuery struct {
	OperationID string
	TenantID    string
	ArmID       string
	RecipeID    string
	Text        string
	Limit       int
	Attribution ProviderDescriptionAttribution
}

// ProviderSemanticContextResolver supplies owner-controlled operation,
// tenant, arm, recipe, and evidence identities for this request. CallerID is
// filled by the router from api-core's verified principal after this resolver
// succeeds. A missing resolver means semantic routing is unavailable.
type ProviderSemanticContextResolver interface {
	ResolveProviderSemanticContext(context.Context) (VerifiedProviderSemanticContext, error)
}

// ProviderRightsDecisionVerifier is implemented at the trusted owner boundary.
// Its implementation must call the canonical W2 rights-decision/v1 verifier
// against freshly resolved source facts and reject unknown or mismatched
// receipts. Evidence references alone are not proof.
type ProviderRightsDecisionVerifier interface {
	VerifyCurrentAllowedProviderRights(context.Context, ProviderDescriptionIdentity) (receiptSHA256 string, err error)
}

// VerifiedProviderSemanticContext can only be created after the canonical
// rights receipt has been rechecked against current owner facts and allowed.
// Its fields stay private so routing cannot mistake raw receipt bytes for a
// verified current decision.
type VerifiedProviderSemanticContext struct {
	identity          ProviderDescriptionIdentity
	rightsEvidenceSHA string
	verified          bool
}

// VerifyProviderSemanticContext is the construction path for an owner
// resolver. The resolver must obtain identity and current owner facts from
// trusted source state, then use a verifier backed by the canonical W2
// rights-decision/v1 API. The verifier must reject unknown or mismatched data.
func VerifyProviderSemanticContext(ctx context.Context, identity ProviderDescriptionIdentity, verifier ProviderRightsDecisionVerifier) (VerifiedProviderSemanticContext, error) {
	if strings.TrimSpace(identity.RightsReceiptURI) == "" || strings.TrimSpace(identity.QualityEvidenceURI) == "" || !isSHA256Hex(identity.QualityEvidenceSHA256) {
		return VerifiedProviderSemanticContext{}, fmt.Errorf("provider semantic evidence identity is incomplete")
	}
	if verifier == nil {
		return VerifiedProviderSemanticContext{}, fmt.Errorf("provider rights receipt verifier unavailable")
	}
	digest, err := verifier.VerifyCurrentAllowedProviderRights(ctx, identity)
	if err != nil {
		return VerifiedProviderSemanticContext{}, fmt.Errorf("embedding rights receipt is not current and allowed: %w", err)
	}
	if !isSHA256Hex(digest) {
		return VerifiedProviderSemanticContext{}, fmt.Errorf("provider rights verifier returned an invalid receipt digest")
	}
	return VerifiedProviderSemanticContext{identity: identity, rightsEvidenceSHA: strings.ToLower(digest), verified: true}, nil
}

type descriptionVector struct {
	ID          string                     `json:"id"`
	Description string                     `json:"description"`
	Fingerprint string                     `json:"fingerprint"`
	Vector      []float64                  `json:"vector"`
	Vectors     [][]float64                `json:"vectors,omitempty"`
	Metadata    aisearch.EmbeddingMetadata `json:"metadata"`
}

// EmbeddingDescriptionIndex is the local in-process provider-description
// index. Startup uses the fleet adapter for admitted semantic routing. It uses the shared ai-go Embedder contract, caches description vectors
// by descriptor fingerprint, and embeds only the query on steady state. A
// failed embedding call never blocks search: it returns the full bounded
// fallback input with the stable routing_index_unavailable reason.
type EmbeddingDescriptionIndex struct {
	embedder  aisearch.Embedder
	mu        sync.Mutex
	entries   map[string]descriptionVector
	cachePath string
	loaded    bool
}

func NewEmbeddingDescriptionIndex(embedder aisearch.Embedder) *EmbeddingDescriptionIndex {
	return &EmbeddingDescriptionIndex{embedder: embedder, entries: make(map[string]descriptionVector)}
}

// NewPersistentEmbeddingDescriptionIndex retains the in-memory constructor's
// behavior while adding a durable cache for production. The cache contains
// only provider descriptions and embedding metadata, never query text.
func NewPersistentEmbeddingDescriptionIndex(embedder aisearch.Embedder, cachePath string) *EmbeddingDescriptionIndex {
	index := NewEmbeddingDescriptionIndex(embedder)
	index.cachePath = strings.TrimSpace(cachePath)
	return index
}

func (i *EmbeddingDescriptionIndex) Shortlist(ctx context.Context, request ProviderDescriptionQuery, profiles []ProviderProfile) ([]ProviderProfile, DescriptionIndexResult) {
	query, limit := request.Text, request.Limit
	if limit <= 0 {
		limit = embeddedFactors.MaxFanoutWidth
	}
	if !request.Valid() {
		return fallbackDescriptionProfiles(query, profiles, limit, reasonRoutingIdentityUnavailable)
	}
	if i == nil || i.embedder == nil {
		return fallbackDescriptionProfiles(query, profiles, limit, reasonRoutingIndexUnavailable)
	}

	queryVector, err := embedDescriptionQuery(ctx, i.embedder, query)
	if err != nil || len(queryVector) == 0 {
		return fallbackDescriptionProfiles(query, profiles, limit, reasonRoutingIndexUnavailable)
	}
	// Score the generation built for this eligible set. Another request may
	// publish a different set (or descriptor revision) before scoring finishes.
	result := DescriptionIndexResult{Total: len(profiles), Scores: make(map[string]float64, len(profiles))}
	entries := i.refresh(ctx, profiles)
	scored := make([]scoredProfile, 0, len(profiles))
	for index, profile := range profiles {
		entry, ok := entries[profile.ProviderID]
		if !ok {
			result.Dropped = append(result.Dropped, profile.ProviderID)
			continue
		}
		score := descriptionVectorScore(queryVector, entry)
		result.Scores[profile.ProviderID] = score
		scored = append(scored, scoredProfile{profile: &profiles[index], score: score})
	}
	if len(scored) == 0 {
		return fallbackDescriptionProfiles(query, profiles, limit, reasonRoutingIndexUnavailable)
	}
	sortScoredProfiles(scored)
	result.Available = true
	return descriptionShortlist(profiles, profilesFromScores(scored, limit), result)
}

func (request ProviderDescriptionQuery) Valid() bool {
	values := []string{
		request.OperationID, request.TenantID, request.ArmID, request.RecipeID,
		request.Text, request.Attribution.CallerID,
		request.Attribution.RightsEvidenceURI, request.Attribution.RightsEvidenceSHA256,
		request.Attribution.QualityEvidenceURI, request.Attribution.QualityEvidenceSHA256,
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return request.Limit > 0 && isSHA256Hex(request.Attribution.RightsEvidenceSHA256) && isSHA256Hex(request.Attribution.QualityEvidenceSHA256)
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

type scoredProfile struct {
	profile *ProviderProfile
	score   float64
}

// Sort references, keeping the request's compiled profiles in their original order.
func sortScoredProfiles(scored []scoredProfile) {
	slices.SortStableFunc(scored, func(a, b scoredProfile) int {
		if order := cmp.Compare(b.score, a.score); order != 0 {
			return order
		}
		return strings.Compare(a.profile.ProviderID, b.profile.ProviderID)
	})
}

func (i *EmbeddingDescriptionIndex) refresh(ctx context.Context, profiles []ProviderProfile) map[string]descriptionVector {
	i.mu.Lock()
	if !i.loaded {
		i.loadLocked()
		i.loaded = true
	}
	// Entries are immutable after publication, including nested vectors.
	previous := i.entries
	unchanged := len(previous) == len(profiles)
	i.mu.Unlock()

	refreshed := make(map[string]descriptionVector, len(profiles))
	for _, profile := range profiles {
		fingerprint := profileFingerprint([]ProviderProfile{profile})
		if entry, ok := previous[profile.ProviderID]; ok && entry.Fingerprint == fingerprint && len(entry.Vectors) > 0 && embeddingMetadataCompatible(entry.Metadata, currentEmbeddingMetadata(entry.Vector)) {
			refreshed[profile.ProviderID] = entry
			continue
		}
		unchanged = false
		vectors := make([][]float64, 0)
		for _, text := range descriptionEmbeddingSegments(profile) {
			vector, err := embedDescriptionDocument(ctx, i.embedder, text)
			if err != nil || len(vector) == 0 {
				continue
			}
			vectors = append(vectors, vector)
		}
		if len(vectors) == 0 {
			continue
		}
		refreshed[profile.ProviderID] = descriptionVector{
			ID: profile.ProviderID, Description: profile.Description, Fingerprint: fingerprint,
			Vector: vectors[0], Vectors: vectors, Metadata: currentEmbeddingMetadata(vectors[0]),
		}
	}
	if !unchanged {
		i.mu.Lock()
		i.entries = refreshed
		i.persistLocked()
		i.mu.Unlock()
	}
	return refreshed
}

func embedDescriptionQuery(ctx context.Context, embedder aisearch.Embedder, query string) ([]float64, error) {
	if taskEmbedder, ok := embedder.(aisearch.TaskEmbedder); ok {
		return taskEmbedder.EmbedQuery(ctx, query)
	}
	return embedder.Embed(ctx, query)
}

func embedDescriptionDocument(ctx context.Context, embedder aisearch.Embedder, document string) ([]float64, error) {
	if taskEmbedder, ok := embedder.(aisearch.TaskEmbedder); ok {
		return taskEmbedder.EmbedDocument(ctx, document)
	}
	return embedder.Embed(ctx, document)
}

// ProviderDescriptionSegments returns the same bounded, identity-enriched
// text units indexed by the live routing shortlist. The Search Hub fleet source
// uses this owner implementation when building a versioned Qdrant generation.
func ProviderDescriptionSegments(profile ProviderProfile) []string {
	return descriptionEmbeddingSegments(profile)
}

// EmbedProviderDescription embeds one source-owned description segment with
// the same document task prefix used by the live router index.
func EmbedProviderDescription(ctx context.Context, embedder aisearch.Embedder, document string) ([]float64, error) {
	if embedder == nil {
		return nil, fmt.Errorf("provider-description embedder is unavailable")
	}
	return embedDescriptionDocument(ctx, embedder, document)
}

func fallbackDescriptionProfiles(query string, profiles []ProviderProfile, limit int, reason string) ([]ProviderProfile, DescriptionIndexResult) {
	return descriptionShortlist(profiles, lexicalProviderShortlist(query, profiles, limit), DescriptionIndexResult{Reason: reason})
}

func descriptionShortlist(profiles, selected []ProviderProfile, result DescriptionIndexResult) ([]ProviderProfile, DescriptionIndexResult) {
	result.Total = len(profiles)
	result.Returned = len(selected)
	seen := make(map[string]struct{}, len(selected))
	for _, profile := range selected {
		seen[profile.ProviderID] = struct{}{}
	}
	for _, profile := range profiles {
		if _, ok := seen[profile.ProviderID]; !ok {
			result.Omitted = append(result.Omitted, profile.ProviderID)
		}
	}
	return selected, result
}

func lexicalDescriptionScore(query string, profile ProviderProfile) float64 {
	if routingProfileExcludesTokens(routeWordTokens(query), profile) {
		return 0
	}
	return lexicalProfileScore(routeQueryTerms(query), providerSearchTokens(profile))
}

func scoreProviderProfiles(query string, profiles []ProviderProfile) ([]scoredProfile, map[string]float64) {
	queryTokens := routeWordTokens(query)
	queryTerms := distinctRouteTerms(queryTokens)
	scored := make([]scoredProfile, 0, len(profiles))
	scores := make(map[string]float64, len(profiles))
	for index, profile := range profiles {
		score := lexicalProfileScore(queryTerms, providerSearchTokens(profile))
		if routingProfileExcludesTokens(queryTokens, profile) {
			score = 0
		}
		scores[profile.ProviderID] = score
		scored = append(scored, scoredProfile{profile: &profiles[index], score: score})
	}
	sortScoredProfiles(scored)
	return scored, scores
}

func providerSearchTokens(profile ProviderProfile) []string {
	if profile.searchTokens != nil {
		return profile.searchTokens
	}
	return routeWordTokens(providerProfileText(profile))
}

func providerIdentityTokens(profile ProviderProfile) []string {
	if profile.identityTokens != nil {
		return profile.identityTokens
	}
	return routeWordTokens(profile.ProviderID)
}

// routingProfileExcludesTokens matches a declared exclusion as an exact
// contiguous phrase. This is negative lexical evidence only: exclusion text is
// never appended to the provider's positive search tokens.
func routingProfileExcludesTokens(queryTokens []string, profile ProviderProfile) bool {
	exclusions := profile.exclusionTokens
	if exclusions == nil && len(profile.Exclusions) > 0 {
		exclusions = routePhraseTokens(profile.Exclusions)
	}
	for _, phrase := range exclusions {
		if tokenSequenceIndex(queryTokens, phrase) >= 0 {
			return true
		}
		used := make([]bool, len(queryTokens))
		matched := true
		for _, excludedToken := range phrase {
			found := false
			for index, queryToken := range queryTokens {
				if used[index] || (queryToken != excludedToken && (len([]rune(queryToken)) < 5 || len([]rune(excludedToken)) < 5 || !oneEditApart(queryToken, excludedToken))) {
					continue
				}
				used[index] = true
				found = true
				break
			}
			if !found {
				matched = false
				break
			}
		}
		if matched && len(phrase) > 0 {
			return true
		}
	}
	return false
}

func profilesFromScores(scored []scoredProfile, limit int) []ProviderProfile {
	if limit <= 0 || limit > len(scored) {
		limit = len(scored)
	}
	out := make([]ProviderProfile, 0, limit)
	for _, item := range scored[:limit] {
		out = append(out, *item.profile)
	}
	return out
}

func routeQueryTerms(query string) []string {
	return distinctRouteTerms(routeWordTokens(query))
}

func distinctRouteTerms(terms []string) []string {
	seen := make(map[string]struct{}, len(terms))
	unique := make([]string, 0, len(terms))
	for _, term := range terms {
		if _, common := routeQueryStopwords[term]; common {
			continue
		}
		if _, exists := seen[term]; exists {
			continue
		}
		seen[term] = struct{}{}
		unique = append(unique, term)
	}
	return unique
}

func lexicalProfileScore(queryTerms, profileTerms []string) float64 {
	var score float64
	for _, queryTerm := range queryTerms {
		for _, profileTerm := range profileTerms {
			if queryTerm == profileTerm {
				score++
				break
			}
		}
	}
	return score
}

var routeQueryStopwords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {}, "by": {},
	"can": {}, "could": {}, "do": {}, "does": {}, "find": {}, "for": {}, "from": {}, "how": {}, "i": {},
	"in": {}, "is": {}, "it": {}, "me": {}, "my": {}, "of": {}, "on": {}, "or": {}, "please": {},
	"search": {}, "should": {}, "the": {}, "their": {}, "then": {}, "this": {}, "to": {}, "was": {}, "what": {},
	"when": {}, "where": {}, "which": {}, "who": {}, "why": {}, "with": {}, "would": {}, "you": {}, "your": {},
}

// exactProviderIdentityMatch recognizes an eligible provider ID only when its
// normalized tokens occur together in the query. It returns a provider only
// when that exact identity is unique in the already-filtered candidate set;
// short generic IDs are ignored to avoid turning ordinary words into resource
// selectors. The caller can then skip embedding and reranking for a named
// resource without widening authorization or scope.
func exactProviderIdentityMatch(query string, profiles []ProviderProfile) (ProviderProfile, bool) {
	queryTokens := routeWordTokens(query)
	var match ProviderProfile
	matches := 0
	for _, profile := range profiles {
		idTokens := providerIdentityTokens(profile)
		if len(idTokens) == 0 || (len(idTokens) == 1 && len([]rune(idTokens[0])) < 6) {
			continue
		}
		if tokenSequenceIndex(queryTokens, idTokens) < 0 {
			continue
		}
		match = profile
		matches++
	}
	return match, matches == 1
}

func tokenSequenceIndex(haystack, needle []string) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for start := 0; start+len(needle) <= len(haystack); start++ {
		matches := true
		for offset := range needle {
			if haystack[start+offset] != needle[offset] {
				matches = false
				break
			}
		}
		if matches {
			return start
		}
	}
	return -1
}

// boundedTypoProviderShortlist adds one bounded edit of lexical evidence only
// when a query token has one eligible owner. Ambiguous typos do not break ties
// or widen selection; exact lexical matches retain their full incumbent score.
func boundedTypoProviderShortlist(query string, profiles []ProviderProfile, limit int) ([]ProviderProfile, map[string]float64, bool) {
	queryTokens := routeWordTokens(query)
	queryTerms := distinctRouteTerms(queryTokens)
	profileTokens := make([][]string, len(profiles))
	excluded := make([]bool, len(profiles))
	for index, profile := range profiles {
		profileTokens[index] = providerSearchTokens(profile)
		excluded[index] = routingProfileExcludesTokens(queryTokens, profile)
	}

	fuzzyEvidence := make([]float64, len(profiles))
	usedTypo := false
	for _, queryToken := range queryTokens {
		if len([]rune(queryToken)) < 5 {
			continue
		}
		ownerIndex := -1
		ambiguousOwner := false
		for index := range profiles {
			if excluded[index] {
				continue
			}
			exactToken := false
			fuzzyToken := false
			for _, profileToken := range profileTokens[index] {
				if profileToken == queryToken {
					exactToken = true
					break
				}
				if _, common := routeQueryStopwords[profileToken]; common {
					// Typo evidence must not make generic query language such as
					// "search" or "find" select an owner by itself.
					continue
				}
				if len([]rune(profileToken)) >= 5 && oneEditApart(queryToken, profileToken) {
					fuzzyToken = true
					break
				}
			}
			if exactToken || !fuzzyToken {
				continue
			}
			if ownerIndex >= 0 && ownerIndex != index {
				ambiguousOwner = true
				break
			}
			ownerIndex = index
		}
		if ownerIndex < 0 || ambiguousOwner {
			continue
		}
		// Fuzzy evidence can break an exact-score tie, but several typo
		// tokens must not accumulate enough weight to outrank one additional
		// exact lexical match owned by another provider.
		fuzzyEvidence[ownerIndex] = 0.35
		usedTypo = true
	}

	scored := make([]scoredProfile, 0, len(profiles))
	scores := make(map[string]float64, len(profiles))
	for index, profile := range profiles {
		score := lexicalProfileScore(queryTerms, profileTokens[index]) + fuzzyEvidence[index]
		if excluded[index] {
			score = 0
		}
		scores[profile.ProviderID] = score
		scored = append(scored, scoredProfile{profile: &profiles[index], score: score})
	}
	sortScoredProfiles(scored)
	return profilesFromScores(scored, limit), scores, usedTypo
}

func providerProfileText(profile ProviderProfile) string {
	return strings.Join([]string{
		profile.ProviderID, profile.Type, profile.Group, profile.Description,
		strings.Join(profile.AnswerSpaces, " "), strings.Join(profile.Intents, " "),
		strings.Join(profile.PositiveExamples, " "),
	}, " ")
}

func routeWordTokens(value string) []string {
	return appendRouteWords(nil, value)
}

func appendRouteWords(tokens []string, value string) []string {
	for word := range strings.FieldsFuncSeq(strings.ToLower(value), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		tokens = append(tokens, word)
	}
	return tokens
}

// oneEditApart accepts one insertion, deletion, substitution, or adjacent
// transposition. The code exits after the second mismatch to keep matching
// cost linear in the candidate token length.
func oneEditApart(left, right string) bool {
	if isASCII(left) && isASCII(right) {
		return oneEditApartASCII(left, right)
	}
	a, b := []rune(left), []rune(right)
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) > 1 || len(a) == 0 {
		return false
	}
	if len(a) == len(b) {
		first := -1
		for i := range a {
			if a[i] == b[i] {
				continue
			}
			if first < 0 {
				first = i
				continue
			}
			return i == first+1 && a[first] == b[i] && a[i] == b[first]
		}
		return first >= 0
	}
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		if i != j {
			return false
		}
		i++
	}
	return true
}

func isASCII(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func oneEditApartASCII(left, right string) bool {
	if len(left) == 0 || len(right) == 0 || absInt(len(left)-len(right)) > 1 {
		return false
	}
	if len(left) == len(right) {
		first, second := -1, -1
		for i := range left {
			if left[i] == right[i] {
				continue
			}
			if first < 0 {
				first = i
			} else if second < 0 {
				second = i
			} else {
				return false
			}
		}
		if first < 0 {
			return false
		}
		if second < 0 {
			return true
		}
		return second == first+1 && left[first] == right[second] && left[second] == right[first]
	}
	longer, shorter := left, right
	if len(left) < len(right) {
		longer, shorter = right, left
	}
	i, j := 0, 0
	skipped := false
	for i < len(longer) && j < len(shorter) {
		if longer[i] == shorter[j] {
			i++
			j++
			continue
		}
		if skipped {
			return false
		}
		skipped = true
		i++
	}
	return true
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func profileFingerprint(profiles []ProviderProfile) string {
	var b strings.Builder
	for _, profile := range profiles {
		fmt.Fprintf(&b, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00", profile.ProviderID, profile.Type, profile.Group, profile.Description, strings.Join(profile.AnswerSpaces, "\x01"), strings.Join(profile.Intents, "\x01"), strings.Join(profile.PositiveExamples, "\x01"), strings.Join(profile.Exclusions, "\x01"))
	}
	return b.String()
}

// Version 5 records the task-prefixed Nomic recipe plus positive route-profile
// segments enriched with registry identity context. Bumping this value is
// intentional: vectors generated with the legacy symmetric recipe must never
// be compared with task-prefixed query vectors or prior representations after
// a restart.
const descriptionIndexPolicyVersion = "5"

// ProviderDescriptionFleetRecipeVersion is the immutable recipe component
// for the source-owned segment composer used by fleet generations.
// v6 binds each point to the exact registry text sent to the encoder.
const ProviderDescriptionFleetRecipeVersion = "provider-description-segments/v6"

// ProviderSegmentDigest identifies one document input within an embedding recipe.
func ProviderSegmentDigest(segment string) string {
	sum := sha256.Sum256([]byte(segment))
	return hex.EncodeToString(sum[:])
}

// RankFleetDescriptions accepts only evidence for current, eligible registry
// segments. A stable provider ID can outlive the description used to embed it.
func RankFleetDescriptions(request ProviderDescriptionQuery, profiles []ProviderProfile, hits []aisearch.SearchResult) ([]ProviderProfile, DescriptionIndexResult) {
	result := DescriptionIndexResult{Total: len(profiles), Scores: make(map[string]float64)}
	if !request.Valid() {
		result.Reason = reasonRoutingIdentityUnavailable
		return nil, result
	}
	byID := make(map[string]*ProviderProfile, len(profiles))
	for i := range profiles {
		byID[profiles[i].ProviderID] = &profiles[i]
	}
	current := make(map[string]map[string]bool)
	for _, hit := range hits {
		id, _ := hit.Payload["provider_id"].(string)
		profile := byID[id]
		if profile == nil || id == "" || hit.Payload["source_id"] != id || hit.Payload["embedding_recipe_id"] != request.RecipeID ||
			math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) {
			continue
		}
		if current[id] == nil {
			current[id] = make(map[string]bool)
			for _, segment := range ProviderDescriptionSegments(*profile) {
				current[id][ProviderSegmentDigest(segment)] = true
			}
		}
		digest, _ := hit.Payload["segment_sha256"].(string)
		if !current[id][digest] {
			continue
		}
		if prior, ok := result.Scores[id]; !ok || hit.Score > prior {
			result.Scores[id] = hit.Score
		}
	}
	if len(result.Scores) == 0 {
		result.Reason = "fleet_semantic_no_results"
		if len(hits) > 0 {
			result.Reason = "fleet_semantic_no_current_evidence"
		}
		return nil, result
	}
	scored := make([]scoredProfile, 0, len(result.Scores))
	for id, score := range result.Scores {
		scored = append(scored, scoredProfile{profile: byID[id], score: score})
	}
	sortScoredProfiles(scored)
	result.Available = true
	return descriptionShortlist(profiles, profilesFromScores(scored, request.Limit), result)
}

// descriptionEmbeddingSegments keeps each registered routing description's
// distinct route examples and responsibilities searchable without storing
// provider-specific rules in the router. Each sentence carries the registry
// identity context so queries that name a provider family, leaf type, or
// scenario can match the same declared routing vocabulary used by the lexical
// fallback. A single long embedding can dilute a decisive sentence; scoring
// the best segment preserves the descriptor's natural-language intent while
// remaining bounded by the registry data.
func descriptionEmbeddingSegments(profile ProviderProfile) []string {
	identity := providerIdentityText(profile)
	if profileHasPositiveRouteProfile(profile) {
		segments := make([]string, 0, len(profile.AnswerSpaces)+len(profile.Intents)+len(profile.PositiveExamples))
		for _, value := range profile.AnswerSpaces {
			segments = append(segments, identity+"; answer space: "+value)
		}
		for _, value := range profile.Intents {
			segments = append(segments, identity+"; intent: "+value)
		}
		for _, value := range profile.PositiveExamples {
			segments = append(segments, identity+"; positive example: "+value)
		}
		return segments
	}
	description := strings.TrimSpace(profile.Description)
	if description == "" {
		return nil
	}
	parts := strings.FieldsFunc(description, func(r rune) bool {
		return r == '.' || r == '!' || r == '?' || r == '\n'
	})
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if len([]rune(part)) >= 12 {
			segments = append(segments, part)
		}
	}
	if len(segments) == 0 {
		segments = []string{description}
	}
	if identity == "" {
		return segments
	}
	enriched := make([]string, 0, len(segments))
	for _, segment := range segments {
		enriched = append(enriched, identity+"; description: "+segment)
	}
	return enriched
}

func profileHasPositiveRouteProfile(profile ProviderProfile) bool {
	return len(profile.AnswerSpaces) > 0 || len(profile.Intents) > 0 || len(profile.PositiveExamples) > 0
}

func providerIdentityText(profile ProviderProfile) string {
	context := make([]string, 0, 3)
	if id := strings.TrimSpace(profile.ProviderID); id != "" {
		context = append(context, "provider: "+id)
	}
	if typ := strings.TrimSpace(profile.Type); typ != "" {
		context = append(context, "type: "+typ)
	}
	if group := strings.TrimSpace(profile.Group); group != "" {
		context = append(context, "group: "+group)
	}
	return strings.Join(context, "; ")
}

func descriptionVectorScore(query []float64, entry descriptionVector) float64 {
	best := cosine(query, entry.Vector)
	for _, vector := range entry.Vectors {
		if score := cosine(query, vector); score > best {
			best = score
		}
	}
	return best
}

func currentEmbeddingMetadata(vector []float64) aisearch.EmbeddingMetadata {
	model := strings.TrimSpace(os.Getenv("SEARCH_HUB_DESCRIPTION_EMBED_MODEL"))
	if model == "" {
		model = aisearch.DefaultEmbedModel
	}
	return aisearch.EmbeddingMetadata{Role: "search-hub.provider-description", Model: model, Dimensions: len(vector), PolicySchemaVersion: descriptionIndexPolicyVersion}
}

func embeddingMetadataCompatible(stored, current aisearch.EmbeddingMetadata) bool {
	return stored.Role == current.Role && stored.Model == current.Model && stored.Dimensions == current.Dimensions && stored.PolicySchemaVersion == current.PolicySchemaVersion
}

func (i *EmbeddingDescriptionIndex) loadLocked() {
	if i.cachePath == "" {
		return
	}
	blob, err := os.ReadFile(i.cachePath)
	if err != nil {
		return
	}
	var entries map[string]descriptionVector
	if json.Unmarshal(blob, &entries) == nil {
		for id, entry := range entries {
			if embeddingMetadataCompatible(entry.Metadata, currentEmbeddingMetadata(entry.Vector)) {
				i.entries[id] = entry
			}
		}
	}
}

func (i *EmbeddingDescriptionIndex) persistLocked() {
	if i.cachePath == "" {
		return
	}
	blob, err := json.Marshal(i.entries)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(i.cachePath), 0o755); err != nil {
		return
	}
	tmp := i.cachePath + ".tmp"
	if err := os.WriteFile(tmp, blob, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, i.cachePath)
}

func cosine(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return -1
	}
	var dot, an, bn float64
	for n := range a {
		dot += a[n] * b[n]
		an += a[n] * a[n]
		bn += b[n] * b[n]
	}
	if an == 0 || bn == 0 {
		return -1
	}
	return dot / (math.Sqrt(an) * math.Sqrt(bn))
}
