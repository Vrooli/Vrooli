package routing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/shared"
)

func testProviderDescriptionQuery(text string, limit int) ProviderDescriptionQuery {
	return ProviderDescriptionQuery{
		OperationID: "operation-test", TenantID: "tenant-test", ArmID: "arm-test", RecipeID: "recipe-test",
		Text: text, Limit: limit,
		Attribution: ProviderDescriptionAttribution{
			CallerID: "caller-test", RightsEvidenceURI: "file:///rights/receipt.json",
			RightsEvidenceSHA256: strings.Repeat("a", 64), QualityEvidenceURI: "file:///quality/evidence.json",
			QualityEvidenceSHA256: strings.Repeat("b", 64),
		},
	}
}

type fixtureDescriptionEmbedder struct{}

func (fixtureDescriptionEmbedder) Available(context.Context) bool { return true }

func (fixtureDescriptionEmbedder) Embed(_ context.Context, text string) ([]float64, error) {
	text = strings.ToLower(text)
	vector := []float64{0, 0, 0}
	if strings.Contains(text, "code") || strings.Contains(text, "command") {
		vector[0] = 1
	}
	if strings.Contains(text, "external") || strings.Contains(text, "web") {
		vector[1] = 1
	}
	if strings.Contains(text, "memory") || strings.Contains(text, "history") {
		vector[2] = 1
	}
	return vector, nil
}

type countingDescriptionEmbedder struct {
	calls  int
	failed map[string]bool
}

type segmentAwareDescriptionEmbedder struct{}

func (segmentAwareDescriptionEmbedder) Available(context.Context) bool { return true }

func (segmentAwareDescriptionEmbedder) Embed(_ context.Context, text string) ([]float64, error) {
	text = strings.ToLower(text)
	if text == "needle" || strings.Contains(text, "needle responsibility") {
		return []float64{1, 0}, nil
	}
	return []float64{0, 1}, nil
}

func (e *countingDescriptionEmbedder) Available(context.Context) bool { return true }

func (e *countingDescriptionEmbedder) Embed(_ context.Context, text string) ([]float64, error) {
	e.calls++
	if e.failed != nil {
		for token := range e.failed {
			if strings.Contains(strings.ToLower(text), token) {
				return nil, errors.New("synthetic embedding failure")
			}
		}
	}
	text = strings.ToLower(text)
	vector := []float64{0, 0, 0}
	if strings.Contains(text, "code") || strings.Contains(text, "command") {
		vector[0] = 1
	}
	if strings.Contains(text, "external") || strings.Contains(text, "web") {
		vector[1] = 1
	}
	if strings.Contains(text, "memory") || strings.Contains(text, "history") {
		vector[2] = 1
	}
	return vector, nil
}

// TestEmbeddingDescriptionIndexShortlistsAndNamesOmissions [REQ:REQ-P0-014]
func TestEmbeddingDescriptionIndexShortlistsAndNamesOmissions(t *testing.T) {
	index := NewEmbeddingDescriptionIndex(fixtureDescriptionEmbedder{})
	profiles := []ProviderProfile{
		{ProviderID: "records", Description: "project memory and history"},
		{ProviderID: "commands", Description: "code and command evidence"},
		{ProviderID: "web", Description: "external web facts"},
	}
	shortlist, result := index.Shortlist(context.Background(), testProviderDescriptionQuery("where is the code command", 2), profiles)
	require.True(t, result.Available)
	require.Equal(t, 3, result.Total)
	require.Equal(t, 2, result.Returned)
	require.Equal(t, []string{"commands", "records"}, []string{shortlist[0].ProviderID, shortlist[1].ProviderID})
	require.Equal(t, []string{"web"}, result.Omitted)
}

func TestEmbeddingDescriptionIndexRanksTheFullCandidateScope(t *testing.T) {
	index := NewEmbeddingDescriptionIndex(fixtureDescriptionEmbedder{})
	profiles := []ProviderProfile{
		{ProviderID: "records", Description: "project memory and history"},
		{ProviderID: "commands", Description: "code and command evidence"},
		{ProviderID: "web", Description: "external web facts"},
	}
	shortlist, result := index.Shortlist(context.Background(), testProviderDescriptionQuery("external web facts", len(profiles)), profiles)
	require.True(t, result.Available)
	require.Equal(t, 3, result.Returned)
	require.Equal(t, []string{"web", "commands", "records"}, []string{shortlist[0].ProviderID, shortlist[1].ProviderID, shortlist[2].ProviderID})
	require.Empty(t, result.Omitted)
}

func TestEmbeddingDescriptionIndexUsesTheBestDescriptionSegment(t *testing.T) {
	index := NewEmbeddingDescriptionIndex(segmentAwareDescriptionEmbedder{})
	profiles := []ProviderProfile{
		{ProviderID: "target", Description: "needle responsibility. unrelated context"},
		{ProviderID: "other", Description: "unrelated context"},
	}

	shortlist, result := index.Shortlist(context.Background(), testProviderDescriptionQuery("needle", 1), profiles)

	require.True(t, result.Available)
	require.Equal(t, []string{"target"}, []string{shortlist[0].ProviderID})
}

func TestEmbeddingDescriptionIndexRefusesMissingCallerIdentityBeforeEmbedding(t *testing.T) {
	embedder := &countingDescriptionEmbedder{}
	index := NewEmbeddingDescriptionIndex(embedder)
	profiles := []ProviderProfile{{ProviderID: "commands", Description: "code and command evidence"}}
	request := testProviderDescriptionQuery("code", 1)
	request.TenantID = ""

	shortlist, result := index.Shortlist(context.Background(), request, profiles)

	require.False(t, result.Available)
	require.Equal(t, "routing_identity_unavailable", result.Reason)
	require.Equal(t, 0, embedder.calls, "missing source identity must refuse before query or document embedding")
	require.Equal(t, []string{"commands"}, []string{shortlist[0].ProviderID}, "lexical fallback remains available")
}

func TestDescriptionEmbeddingSegmentsCarryRegistryContext(t *testing.T) {
	segments := descriptionEmbeddingSegments(ProviderProfile{
		ProviderID:  "knowledge-observatory.docs",
		Type:        "doc",
		Group:       "knowledge-observatory",
		Description: "Project guides. Searchable references.",
	})

	require.Equal(t, []string{
		"provider: knowledge-observatory.docs; type: doc; group: knowledge-observatory; description: Project guides",
		"provider: knowledge-observatory.docs; type: doc; group: knowledge-observatory; description: Searchable references",
	}, segments)
}

func TestDescriptionEmbeddingSegmentsPreferPositiveRouteProfile(t *testing.T) {
	segments := descriptionEmbeddingSegments(ProviderProfile{
		ProviderID:       "code-facts.contracts",
		Type:             "contract",
		Group:            "code-facts",
		Description:      "ordinary implementation details that are not the contract owner",
		AnswerSpaces:     []string{"service_contract"},
		Intents:          []string{"locate", "explain"},
		PositiveExamples: []string{"where is the RPC declared"},
		Exclusions:       []string{"ordinary implementation"},
	})

	require.Equal(t, []string{
		"provider: code-facts.contracts; type: contract; group: code-facts; answer space: service_contract",
		"provider: code-facts.contracts; type: contract; group: code-facts; intent: locate",
		"provider: code-facts.contracts; type: contract; group: code-facts; intent: explain",
		"provider: code-facts.contracts; type: contract; group: code-facts; positive example: where is the RPC declared",
	}, segments)
	for _, segment := range segments {
		require.NotContains(t, segment, "ordinary implementation")
	}
}

func TestBuildRoutingTraceCandidatesCapturesBoundedStageEvidence(t *testing.T) {
	semantic := []ProviderProfile{{ProviderID: "dense", Description: "contract"}, {ProviderID: "shared"}}
	lexical := []ProviderProfile{{ProviderID: "shared", Description: "contract"}, {ProviderID: "exact", Description: "implementation"}}
	union := boundedProviderEvidenceUnion(semantic, lexical, 2)
	selected := []ProviderProfile{{ProviderID: "shared"}, {ProviderID: "exact"}}
	evidence := buildRoutingTraceCandidates("contract implementation", semantic, lexical, union, semantic, selected, map[string]float64{"dense": 0.9, "shared": 0.8}, map[string]float64{"dense": 0.3, "shared": 0.8})

	require.Len(t, evidence, 3)
	byID := make(map[string]*sharedv1.ProviderRoutingEvidence, len(evidence))
	for _, item := range evidence {
		byID[item.GetProviderId()] = item
	}
	require.Equal(t, int32(1), byID["dense"].GetDenseRank())
	require.Equal(t, int32(1), byID["shared"].GetLexicalRank())
	require.True(t, byID["shared"].GetInEvidenceUnion())
	require.Equal(t, int32(1), byID["dense"].GetCrossEncoderRank())
	require.True(t, byID["shared"].GetSelected())
	require.True(t, byID["exact"].GetSelected())
}

func TestFuseProviderRankingsKeepsConsensusAndFallbackSignals(t *testing.T) {
	semantic := []ProviderProfile{{ProviderID: "semantic"}, {ProviderID: "shared"}, {ProviderID: "other"}}
	lexical := []ProviderProfile{{ProviderID: "shared"}, {ProviderID: "lexical"}, {ProviderID: "other"}}
	fused := fuseProviderRankings(semantic, lexical)
	require.Equal(t, []string{"shared", "other", "semantic", "lexical"}, []string{fused[0].ProviderID, fused[1].ProviderID, fused[2].ProviderID, fused[3].ProviderID})
}

func TestBoundedProviderEvidenceUnionRetainsBothTopWindows(t *testing.T) {
	semantic := []ProviderProfile{{ProviderID: "dense-1"}, {ProviderID: "dense-2"}, {ProviderID: "dense-3"}}
	lexical := []ProviderProfile{{ProviderID: "exact-1"}, {ProviderID: "exact-2"}, {ProviderID: "exact-3"}}

	union := boundedProviderEvidenceUnion(semantic, lexical, 2)

	require.ElementsMatch(t, []string{"dense-1", "dense-2", "exact-1", "exact-2"}, profileIDs(union))
}

func TestGuardedSemanticSelectionPreservesLexicalFloorAndAllowsStrongParaphrase(t *testing.T) {
	semantic := []ProviderProfile{
		{ProviderID: "semantic-win"},
		{ProviderID: "semantic-other"},
		{ProviderID: "semantic-third"},
	}
	lexical := []ProviderProfile{
		{ProviderID: "lexical-one"},
		{ProviderID: "lexical-two"},
		{ProviderID: "lexical-three"},
	}
	picked := []ProviderProfile{
		{ProviderID: "semantic-win"},
		{ProviderID: "lexical-two"},
		{ProviderID: "lexical-one"},
	}

	selected := guardedSemanticProviderSelection("", picked, semantic, lexical, 3, nil)

	require.Equal(t, []string{"semantic-win", "lexical-two", "lexical-one"}, profileIDs(selected))
}

func TestGuardedSemanticSelectionFallsBackToTheLexicalFloor(t *testing.T) {
	semantic := []ProviderProfile{
		{ProviderID: "semantic-one"},
		{ProviderID: "semantic-two"},
		{ProviderID: "semantic-three"},
		{ProviderID: "semantic-four"},
	}
	lexical := []ProviderProfile{{ProviderID: "lexical-one"}, {ProviderID: "lexical-two"}}
	picked := []ProviderProfile{{ProviderID: "semantic-four"}, {ProviderID: "lexical-one"}}

	selected := guardedSemanticProviderSelection("", picked, semantic, lexical, 2, nil)

	require.Equal(t, []string{"lexical-one", "lexical-two"}, profileIDs(selected))
}

func TestGuardedSemanticSelectionKeepsCrossEncoderOrderForLexicalFloor(t *testing.T) {
	semantic := []ProviderProfile{
		{ProviderID: "semantic-one"},
		{ProviderID: "semantic-two"},
	}
	lexical := []ProviderProfile{
		{ProviderID: "lexical-one"},
		{ProviderID: "lexical-two"},
		{ProviderID: "lexical-three"},
	}
	picked := []ProviderProfile{
		{ProviderID: "lexical-two"},
		{ProviderID: "lexical-one"},
		{ProviderID: "semantic-two"},
	}

	selected := guardedSemanticProviderSelection("", picked, semantic, lexical, 3, nil)

	require.Equal(t, []string{"lexical-two", "lexical-one", "lexical-three"}, profileIDs(selected))
}

func TestGuardedSemanticSelectionRequiresCrossEncoderScoreAdvantage(t *testing.T) {
	semantic := []ProviderProfile{{ProviderID: "semantic-win"}}
	lexical := []ProviderProfile{{ProviderID: "lexical-one"}, {ProviderID: "lexical-two"}}
	picked := []ProviderProfile{semantic[0], lexical[0]}
	scores := map[string]float64{
		"semantic-win": 0.72,
		"lexical-one":  0.81,
		"lexical-two":  0.73,
	}

	selected := guardedSemanticProviderSelection("", picked, semantic, lexical, 2, scores)

	require.Equal(t, []string{"lexical-one", "lexical-two"}, profileIDs(selected))
}

func TestGuardedSemanticSelectionRejectsLexicallyUnrelatedReplacement(t *testing.T) {
	semantic := []ProviderProfile{{ProviderID: "memory", Type: "record", Description: "prior coding-agent work"}}
	lexical := []ProviderProfile{
		{ProviderID: "docs", Type: "doc", Description: "project documentation and layers guide"},
		{ProviderID: "code", Type: "code", Description: "project documentation implementation reference"},
	}
	picked := []ProviderProfile{{ProviderID: "memory"}, {ProviderID: "docs"}}
	scores := map[string]float64{"memory": 0.9, "docs": 0.4, "code": 0.3}

	selected := guardedSemanticProviderSelection("project documentation layers", picked, semantic, lexical, 2, scores)

	require.Equal(t, []string{"docs", "code"}, profileIDs(selected))
}

func TestLexicalCompatibilityAllowsNearlyMatchingSameType(t *testing.T) {
	lexical := []ProviderProfile{
		{ProviderID: "docs-primary", Type: "doc", Description: "project documentation guide layers"},
		{ProviderID: "docs-secondary", Type: "doc", Description: "project documentation reference"},
	}
	candidate := ProviderProfile{ProviderID: "docs-semantic", Type: "doc", Description: "project guides"}

	require.True(t, lexicalCompatibilityWithFloor("project documentation layers", candidate, lexical))
}

// TestDescriptionIndexUnavailableUsesBoundedFallbackReason [REQ:REQ-P0-014]
func TestDescriptionIndexUnavailableUsesBoundedFallbackReason(t *testing.T) {
	index := NewEmbeddingDescriptionIndex(nil)
	profiles := []ProviderProfile{{ProviderID: "a", Description: "unrelated"}, {ProviderID: "b", Description: "database commands"}, {ProviderID: "c", Description: "unrelated"}}
	shortlist, result := index.Shortlist(context.Background(), testProviderDescriptionQuery("database commands", 2), profiles)
	require.False(t, result.Available)
	require.Equal(t, "routing_index_unavailable", result.Reason)
	require.Equal(t, []string{"b", "a"}, []string{shortlist[0].ProviderID, shortlist[1].ProviderID})
	require.Equal(t, []string{"c"}, result.Omitted)
}

func TestDescriptionIndexFallbackIsDeterministic(t *testing.T) {
	index := NewEmbeddingDescriptionIndex(nil)
	profiles := []ProviderProfile{{ProviderID: "z", Description: "code"}, {ProviderID: "a", Description: "code"}, {ProviderID: "m", Description: "other"}}
	first, _ := index.Shortlist(context.Background(), testProviderDescriptionQuery("code", 2), profiles)
	second, _ := index.Shortlist(context.Background(), testProviderDescriptionQuery("code", 2), profiles)
	require.Equal(t, []string{"a", "z"}, []string{first[0].ProviderID, first[1].ProviderID})
	require.Equal(t, []string{first[0].ProviderID, first[1].ProviderID}, []string{second[0].ProviderID, second[1].ProviderID})
}

func TestDescriptionIndexDropsOnlyFailedEntry(t *testing.T) {
	index := NewEmbeddingDescriptionIndex(&countingDescriptionEmbedder{failed: map[string]bool{"bad corpus": true}})
	profiles := []ProviderProfile{{ProviderID: "good", Description: "code commands"}, {ProviderID: "bad", Description: "bad corpus"}}
	shortlist, result := index.Shortlist(context.Background(), testProviderDescriptionQuery("code commands", 1), profiles)
	require.Equal(t, []string{"good"}, []string{shortlist[0].ProviderID})
	require.Equal(t, []string{"bad"}, result.Dropped)
}

func TestLexicalDescriptionScoreUsesDistinctExactContentTokens(t *testing.T) {
	profile := ProviderProfile{ProviderID: "cli-health.commands", Type: "command", Description: "CLI commands"}
	require.Zero(t, lexicalDescriptionScore("a", profile), "common stopwords cannot create a provider match")
	require.Zero(t, lexicalDescriptionScore("mand", profile), "substring fragments cannot create a provider match")
	require.Equal(t, float64(2), lexicalDescriptionScore("cli command command", profile), "query terms are exact and counted once")
	actionOnly := ProviderProfile{ProviderID: "records", Type: "record", Description: "Search and find records"}
	require.Zero(t, lexicalDescriptionScore("search find", actionOnly), "generic retrieval verbs cannot select owners without a content term")
	excluded := ProviderProfile{
		ProviderID: "contracts", Type: "contract", Description: "ordinary implementation references",
		Exclusions: []string{"ordinary implementation"},
	}
	require.Zero(t, lexicalDescriptionScore("ordinary implementation", excluded), "declared exclusions cannot create positive lexical evidence")
	require.Greater(t, lexicalDescriptionScore("implementation", excluded), float64(0), "partial exclusion overlap does not over-veto unrelated requests")
	typoRanked, typoScores, _ := routeProviderShortlist("ordinary implementatio", []ProviderProfile{excluded}, 1, routeTypoPolicyOneEditUnique)
	require.Empty(t, positiveScoredProfiles(typoRanked, typoScores, 1), "one-edit query matches to a declared exclusion remain ineligible")

	genericAction := []ProviderProfile{{ProviderID: "search-owner", Type: "search", Description: "Search and find documents"}}
	for _, query := range []string{"searhc", "pleaes"} {
		ranked, scores, usedTypo := routeProviderShortlist(query, genericAction, 1, routeTypoPolicyOneEditUnique)
		require.False(t, usedTypo, "%q should not fuzzy-match generic query language into an owner", query)
		require.Empty(t, positiveScoredProfiles(ranked, scores, 1))
	}
	elaborated, elaboratedScores, elaboratedTypo := routeProviderShortlist("pleaes find command", append(genericAction,
		ProviderProfile{ProviderID: "command-owner", Type: "command", Description: "CLI commands execute"}), 2, routeTypoPolicyOneEditUnique)
	require.False(t, elaboratedTypo, "the generic misspelling must not add fuzzy owner evidence")
	require.Equal(t, "command-owner", elaborated[0].ProviderID)
	require.Zero(t, elaboratedScores["search-owner"])
}

// TestDescriptionIndexReembedsOnlyChangedDescriptorAndSurvivesRestart [REQ:REQ-P0-014]
func TestDescriptionIndexReembedsOnlyChangedDescriptorAndSurvivesRestart(t *testing.T) {
	cache := t.TempDir() + "/description-index.json"
	firstEmbedder := &countingDescriptionEmbedder{}
	profiles := []ProviderProfile{{ProviderID: "a", Description: "code commands"}, {ProviderID: "b", Description: "external web"}}
	first := NewPersistentEmbeddingDescriptionIndex(firstEmbedder, cache)
	first.Shortlist(context.Background(), testProviderDescriptionQuery("code", 1), profiles)
	firstCalls := firstEmbedder.calls
	first.Shortlist(context.Background(), testProviderDescriptionQuery("code", 1), []ProviderProfile{{ProviderID: "a", Description: "changed code commands"}, profiles[1]})
	require.Equal(t, firstCalls+2, firstEmbedder.calls, "one query and one changed descriptor should be embedded")

	secondEmbedder := &countingDescriptionEmbedder{}
	second := NewPersistentEmbeddingDescriptionIndex(secondEmbedder, cache)
	second.Shortlist(context.Background(), testProviderDescriptionQuery("code", 1), []ProviderProfile{{ProviderID: "a", Description: "changed code commands"}, profiles[1]})
	require.Equal(t, 1, secondEmbedder.calls, "restart should reuse persisted descriptor vectors and embed only the query")
}

func TestDescriptionIndexInvalidatesPersistedVectorsWhenModelChanges(t *testing.T) {
	t.Setenv("SEARCH_HUB_DESCRIPTION_EMBED_MODEL", "model-a")
	cache := t.TempDir() + "/description-index.json"
	profiles := []ProviderProfile{{ProviderID: "a", Description: "code commands"}, {ProviderID: "b", Description: "external web"}}
	firstEmbedder := &countingDescriptionEmbedder{}
	NewPersistentEmbeddingDescriptionIndex(firstEmbedder, cache).Shortlist(context.Background(), testProviderDescriptionQuery("code", 1), profiles)

	t.Setenv("SEARCH_HUB_DESCRIPTION_EMBED_MODEL", "model-b")
	secondEmbedder := &countingDescriptionEmbedder{}
	NewPersistentEmbeddingDescriptionIndex(secondEmbedder, cache).Shortlist(context.Background(), testProviderDescriptionQuery("code", 1), profiles)
	require.Equal(t, 3, secondEmbedder.calls, "model change must invalidate both cached descriptor vectors plus the query")
}

func TestBoundedTypoProviderShortlistRequiresUniqueOwnerAndKeepsExactHitsAhead(t *testing.T) {
	profiles := []ProviderProfile{
		{ProviderID: "command-owner", Type: "command", Description: "Run a command"},
		{ProviderID: "workflow-owner", Type: "workflow", Description: "Fitness tracker workflow"},
	}
	shortlist, scores, usedTypo := boundedTypoProviderShortlist("commnad workflow", profiles, len(profiles))
	require.True(t, usedTypo)
	require.Equal(t, "workflow-owner", shortlist[0].ProviderID, "one exact token outranks the typo-only owner")
	require.InDelta(t, 0.35, scores["command-owner"], 0.0001)

	ambiguous := []ProviderProfile{
		{ProviderID: "command-a", Description: "command tools"},
		{ProviderID: "command-b", Description: "command tools"},
	}
	_, ambiguousScores, ambiguousUsed := boundedTypoProviderShortlist("commnad", ambiguous, len(ambiguous))
	require.False(t, ambiguousUsed, "the same typo matching two owners must not break ambiguity")
	require.Zero(t, ambiguousScores["command-a"])
	require.Zero(t, ambiguousScores["command-b"])
}

func TestMultipleTypoTokensCannotOutweighAnExactOwnerSignal(t *testing.T) {
	profiles := []ProviderProfile{
		{ProviderID: "typo-owner", Description: "command metrics settings"},
		{ProviderID: "exact-owner", Description: "workflow tracker"},
	}
	shortlist, scores, usedTypo := boundedTypoProviderShortlist("commnad metrcis setings workflow", profiles, len(profiles))
	require.True(t, usedTypo)
	require.Equal(t, "exact-owner", shortlist[0].ProviderID, "several typo matches must not overtake one exact query token")
	require.InDelta(t, 0.35, scores["typo-owner"], 0.0001, "typo evidence is capped per eligible owner")
}

func TestExactProviderIdentityMatchRequiresUniqueContiguousIdentity(t *testing.T) {
	profiles := []ProviderProfile{
		{ProviderID: "knowledge-observatory.docs"},
		{ProviderID: "small"},
	}
	got, ok := exactProviderIdentityMatch("find something in Knowledge Observatory Docs", profiles)
	require.True(t, ok)
	require.Equal(t, "knowledge-observatory.docs", got.ProviderID)

	_, ok = exactProviderIdentityMatch("knowledge unrelated observatory docs", profiles)
	require.False(t, ok, "identity tokens must be contiguous")
	_, ok = exactProviderIdentityMatch("small", profiles)
	require.False(t, ok, "short generic identities must not act as named-resource selectors")

	_, ok = exactProviderIdentityMatch("open alpha beta", []ProviderProfile{
		{ProviderID: "alpha.beta"},
		{ProviderID: "alpha-beta"},
	})
	require.False(t, ok, "normalization collisions must remain ambiguous")
}

func TestExactProviderDescriptorIdentityMatchPreservesAmbiguityAndEligibility(t *testing.T) {
	active := []*registryv1.ProviderDescriptor{
		{ProviderId: "knowledge-observatory.docs", Type: "doc", Endpoint: &registryv1.Endpoint{}},
		{ProviderId: "unavailable.skills", Type: "skill"},
	}
	match, ok := exactProviderDescriptorIdentityMatch("find Knowledge Observatory Docs", active)
	require.True(t, ok)
	require.Equal(t, "knowledge-observatory.docs", match.GetProviderId())

	active = append(active, &registryv1.ProviderDescriptor{ProviderId: "knowledge-observatory-docs", Type: "doc", Endpoint: &registryv1.Endpoint{}})
	match, ok = exactProviderDescriptorIdentityMatch("find Knowledge Observatory Docs", active)
	require.False(t, ok, "normalized ID collisions remain ambiguous")
	require.Nil(t, match)
}

func TestAutoSelectExactProviderIdentityHonorsDeclaredExclusions(t *testing.T) {
	provider := &registryv1.ProviderDescriptor{
		ProviderId: "knowledge-observatory.docs",
		Type:       "doc",
		Endpoint:   &registryv1.Endpoint{},
		RoutingProfile: &registryv1.RoutingProfile{
			Exclusions: []string{"database schema"},
		},
	}
	r := &Router{factors: defaultRouterFactorValues()}
	selection := r.autoSelect(
		context.Background(), &eligibleProviders{descriptors: []*registryv1.ProviderDescriptor{provider}},
		"search Knowledge Observatory Docs for database schema",
		RetrievalStrategy{Name: "test-exclusion", Stages: []RetrievalStage{{Kind: StageLexical}}}.snapshot(6),
	)
	require.Empty(t, selection.targets, "named identity must not bypass an explicit exclusion")
	require.Equal(t, "routing_profile_exclusion", selection.reason)
	require.Equal(t, "routing_profile_exclusion", selection.trace.GetSelectionReason())
}

func TestAutoSelectExactProviderIdentitySkipsModelStages(t *testing.T) {
	provider := &registryv1.ProviderDescriptor{
		ProviderId: "knowledge-observatory.docs",
		Type:       "doc",
		Endpoint:   &registryv1.Endpoint{},
	}
	r := &Router{}
	selection := r.autoSelect(
		WithRoutingEvaluation(context.Background()), &eligibleProviders{descriptors: []*registryv1.ProviderDescriptor{provider}}, "search Knowledge Observatory Docs",
		RetrievalStrategy{Name: "test-semantic", Stages: []RetrievalStage{{Kind: StageEmbedding}, {Kind: StageCrossEncoder}}}.snapshot(6),
	)
	require.Equal(t, []string{"knowledge-observatory.docs"}, profileIDs(buildProfiles(selection.targets)))
	require.Contains(t, selection.explain[0], "exact eligible provider identity")
	require.False(t, selection.fallback)
	require.Equal(t, selectorLegLexical, selection.leg)
	require.Equal(t, 1, selection.selected)
	require.False(t, selection.bounded)
	require.Empty(t, selection.indexReason)
	require.Equal(t, "exact_provider_identity", selection.reason)
	require.Equal(t, "exact_provider_identity", selection.trace.GetSelectionReason())
	require.Len(t, selection.trace.GetCandidates(), 1)
}

func TestOneEditApartIsBounded(t *testing.T) {
	for _, pair := range [][2]string{{"commnad", "command"}, {"comand", "command"}, {"command", "commands"}, {"command", "comxand"}, {"café", "cafe"}} {
		require.True(t, oneEditApart(pair[0], pair[1]), "%q and %q should be one edit apart", pair[0], pair[1])
	}
	for _, pair := range [][2]string{{"commndx", "command"}, {"command", "command"}, {"tiny", "toolong"}} {
		require.False(t, oneEditApart(pair[0], pair[1]), "%q and %q should not be one edit apart", pair[0], pair[1])
	}
}

func BenchmarkDescriptionIndexShortlist(b *testing.B) {
	profiles := make([]ProviderProfile, 250)
	for n := range profiles {
		profiles[n] = ProviderProfile{
			ProviderID:  fmt.Sprintf("provider-%03d", n),
			Group:       "project knowledge",
			Type:        "documentation",
			Description: fmt.Sprintf("Searchable project documentation for subsystem %d, ownership, contracts, and operational behavior.", n),
		}
	}

	b.ReportAllocs()
	for _, size := range []int{25, 100, 250} {
		b.Run(fmt.Sprintf("providers-%d", size), func(b *testing.B) {
			corpus := profiles[:size]
			index := NewEmbeddingDescriptionIndex(fixtureDescriptionEmbedder{})
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				index.Shortlist(context.Background(), testProviderDescriptionQuery("where are the project contracts documented", 8), corpus)
			}
		})
	}
}

func BenchmarkProviderRouteShortlists(b *testing.B) {
	for _, size := range []int{34, 250} {
		profiles := make([]ProviderProfile, size)
		descriptors := make([]*registryv1.ProviderDescriptor, size)
		for n := range profiles {
			profiles[n] = ProviderProfile{
				ProviderID:  fmt.Sprintf("provider-%03d.docs", n),
				Group:       "project knowledge",
				Type:        "documentation",
				Description: fmt.Sprintf("Searchable project documentation for subsystem %d, ownership, contracts, and operational behavior.", n),
			}
			descriptors[n] = &registryv1.ProviderDescriptor{
				ProviderId: profiles[n].ProviderID, Type: profiles[n].Type, Description: profiles[n].Description,
				Endpoint: &registryv1.Endpoint{},
			}
		}
		profiles[0].ProviderID = "cli-health.commands"
		profiles[0].Type = "command"
		profiles[0].Description = "CLI commands for scenario operations"
		descriptors[0].ProviderId = profiles[0].ProviderID
		descriptors[0].Type = profiles[0].Type
		descriptors[0].Description = profiles[0].Description
		for index := range profiles {
			profiles[index].identityTokens = routeWordTokens(profiles[index].ProviderID)
			profiles[index].searchTokens = routeWordTokens(providerProfileText(profiles[index]))
		}
		exclusionProfiles := append([]ProviderProfile(nil), profiles...)
		for index := range exclusionProfiles {
			if index%2 == 0 {
				exclusionProfiles[index].Exclusions = []string{"search subsystem"}
				exclusionProfiles[index].exclusionTokens = routePhraseTokens(exclusionProfiles[index].Exclusions)
			}
		}

		b.Run(fmt.Sprintf("providers-%d/exact-identity", size), func(b *testing.B) {
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				exactProviderIdentityMatch("find CLI Health Commands", profiles)
			}
		})
		b.Run(fmt.Sprintf("providers-%d/compound", size), func(b *testing.B) {
			router := &Router{factors: defaultRouterFactorValues()}
			strategy := RetrievalStrategy{Name: "benchmark", Stages: []RetrievalStage{{Kind: StageLexical}}}.snapshot(6)
			parts := []string{"find CLI commands", "search subsystem 17 documentation"}
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				pool := &eligibleProviders{descriptors: descriptors}
				selection := router.autoSelect(context.Background(), pool, "find CLI commands and search subsystem 17 documentation", strategy)
				addIntentProviders(selection.targets, pool, parts, "")
			}
		})
		b.Run(fmt.Sprintf("providers-%d/auto-select-exact-identity", size), func(b *testing.B) {
			b.ReportAllocs()
			router := &Router{factors: defaultRouterFactorValues()}
			strategy := RetrievalStrategy{Name: "benchmark", Stages: []RetrievalStage{{Kind: StageLexical}}}.snapshot(6)
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				router.autoSelect(context.Background(), &eligibleProviders{descriptors: descriptors}, "find CLI Health Commands", strategy)
			}
		})
		b.Run(fmt.Sprintf("providers-%d/lexical", size), func(b *testing.B) {
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				routeProviderShortlist("search subsystem 17 documentation", profiles, 6, "")
			}
		})
		b.Run(fmt.Sprintf("providers-%d/typo", size), func(b *testing.B) {
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				routeProviderShortlist("search commnad", profiles, 6, routeTypoPolicyOneEditUnique)
			}
		})
		b.Run(fmt.Sprintf("providers-%d/lexical-exclusion", size), func(b *testing.B) {
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				routeProviderShortlist("search subsystem 17 documentation", exclusionProfiles, 6, "")
			}
		})
	}
}

func TestDescriptionRefreshPinsRequestGeneration(t *testing.T) {
	index := NewEmbeddingDescriptionIndex(fixtureDescriptionEmbedder{})
	first := index.refresh(t.Context(), []ProviderProfile{{ProviderID: "same", Description: "old description"}})
	second := index.refresh(t.Context(), []ProviderProfile{{ProviderID: "same", Description: "new description"}})
	index.refresh(t.Context(), nil)
	require.Equal(t, "old description", first["same"].Description)
	require.Equal(t, "new description", second["same"].Description)
	require.Empty(t, index.entries)
}

func TestRouteShortlistKeepsTiesBeyondLimit(t *testing.T) {
	profiles := []ProviderProfile{{ProviderID: "z.docs", Type: "workflow"}, {ProviderID: "a.docs", Type: "workflow"}, {ProviderID: "b.docs", Type: "workflow"}}
	for _, policy := range []string{"", routeTypoPolicyOneEditUnique} {
		ranked, scores, _ := routeProviderShortlist("workflow", profiles, 2, policy)
		require.Equal(t, []string{"a.docs", "b.docs"}, profileIDs(ranked))
		require.Positive(t, scores["z.docs"])
		require.Equal(t, scores["b.docs"], scores["z.docs"])
		require.Equal(t, "z.docs", profiles[0].ProviderID)
	}
}
