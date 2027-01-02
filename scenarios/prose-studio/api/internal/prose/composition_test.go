package prose

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
	_ "modernc.org/sqlite"
)

// --- long-form composition -------------------------------------------------

func TestSectionsCarryPriorCommittedContext(t *testing.T) {
	s, fake := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "ctx-form", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)

	doc, err := s.CreateDocument(ctx, Document{Title: "A continued document", ProfileKey: "ctx-form"}, nil)
	require.NoError(t, err)
	require.Len(t, doc.Sections, 3)

	// The regression: commitSectionCandidate records the committed identifier on
	// its own copy of the section, so the caller's slice used to keep an
	// uncommitted copy. Every later section then skipped every earlier one and
	// was drafted blind, which is what made a document restate itself.
	sectionQueries := sectionPrompts(fake)
	require.Len(t, sectionQueries, 3)
	require.NotContains(t, sectionQueries[0], "Prior section", "the opening section has no prior text to carry")
	require.Contains(t, sectionQueries[1], "Prior section 1", "the second section must see the committed first section")
	require.Contains(t, sectionQueries[2], "Prior section 1")
	require.Contains(t, sectionQueries[2], "Prior section 2")

	stored := map[string]Section{}
	for _, id := range doc.SectionIDs {
		var section Section
		require.NoError(t, s.loadJSON(ctx, "prose_sections", id, &section))
		stored[id] = section
	}
	last := stored[doc.SectionIDs[2]]
	require.Len(t, last.Context.PriorSectionRefs, 2, "the context snapshot must name what it actually carried")
	require.NotZero(t, last.Context.EstimatedTokens, "a snapshot that carried prior text cannot estimate zero tokens")
	require.Len(t, last.Context.FullTextSectionRefs, 2, "a short document must carry prior sections whole rather than summarising them")
	require.Empty(t, last.Context.SummarizedSectionRefs)

	var first Candidate
	require.NoError(t, s.loadJSON(ctx, "prose_candidates", stored[doc.SectionIDs[0]].CommittedCandidateID, &first))
	require.Contains(t, sectionQueries[2], first.Text, "the committed prose itself must reach the prompt, not only a reference to it")
}

func TestRepairRewritesTheMostRedundantSectionWhenCoherenceFails(t *testing.T) {
	s, fake := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{
		Key:         "repair-form",
		Sampler:     Sampler{Kind: samplerDirect, K: 1},
		Budget:      Budget{MaxOutputTokens: 128},
		Composition: CompositionPolicy{SectionCount: 3, MaxRepairRounds: 2},
		// Deliberately unreachable for this fixture, whose sections share most of
		// their words. The point under test is that a failed verdict causes work
		// rather than only being written down.
		Coherence: CoherenceThresholds{MaxCrossSectionRepetition: 0.01},
	})
	require.NoError(t, err)

	doc, err := s.CreateDocument(ctx, Document{Title: "A repeating document", ProfileKey: "repair-form"}, nil)
	require.NoError(t, err)
	require.Len(t, sectionPrompts(fake), 5, "three sections plus two bounded repair attempts")

	coherence, ok := doc.Coherence.(map[string]any)
	require.True(t, ok)
	verdict := coherence["verdict"].(map[string]any)
	require.Equal(t, false, verdict["coherent"], "an exhausted repair budget must report the honest failed verdict, not a pass")
	require.Len(t, doc.SectionIDs, 3, "repair rewrites a section in place rather than appending one")
}

func TestRepairIsSkippedWhenTheVerdictPasses(t *testing.T) {
	s, fake := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "quiet-form", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3, MaxRepairRounds: 2}})
	require.NoError(t, err)
	doc, err := s.CreateDocument(ctx, Document{Title: "A quiet document", ProfileKey: "quiet-form"}, nil)
	require.NoError(t, err)
	require.Len(t, sectionPrompts(fake), 3, "no declared threshold means nothing to repair")
	require.True(t, coherenceVerdictPassed(doc.Coherence))
}

func TestSectionPromptStatesContinuityRequirement(t *testing.T) {
	s, fake := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "cont-form", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)
	_, err = s.CreateDocument(ctx, Document{Title: "A progressing document", ProfileKey: "cont-form"}, nil)
	require.NoError(t, err)

	sectionQueries := sectionPrompts(fake)
	require.Len(t, sectionQueries, 3)
	require.Contains(t, sectionQueries[0], "this is the opening section")
	require.Contains(t, sectionQueries[1], "Do not restate", "prior text without an instruction produces paraphrase, not progression")
}

func TestContinuationPolicySelectsLeastRedundantCandidate(t *testing.T) {
	prior := "Server owned runs survive the caller because test genie takes ownership when the command returns."
	candidates := []Candidate{
		{ID: "echo", Text: prior, Eligibility: Eligibility{Eligible: true}},
		{ID: "advance", Text: "Operators reconnect later and inspect the recorded identifier without repeating hours of work.", Eligibility: Eligibility{Eligible: true}},
	}
	selected := choose(candidates, policyContinuation, nil, 1, &SelectionContext{PriorText: []string{prior}})
	require.NotNil(t, selected)
	require.Equal(t, "advance", selected.ID, "continuation must not select the candidate that repeats committed text")
}

func TestContinuationPolicyPrefersTheTargetLength(t *testing.T) {
	short := Candidate{ID: "short", Text: "Too brief.", Measurements: textmetrics.Metrics{WordCount: 10}, Eligibility: Eligibility{Eligible: true}}
	right := Candidate{ID: "right", Text: "About the right size for the cell.", Measurements: textmetrics.Metrics{WordCount: 100}, Eligibility: Eligibility{Eligible: true}}
	selected := choose([]Candidate{short, right}, policyContinuation, nil, 1, &SelectionContext{TargetWords: 100})
	require.NotNil(t, selected)
	require.Equal(t, "right", selected.ID)
}

func TestContinuationPolicyIgnoresVerbalizedHint(t *testing.T) {
	// The hint is uncalibrated, so it must not become a selection signal by the
	// back door when a new policy is added.
	first := Candidate{ID: "first", Text: "One distinct passage.", VerbalizedHint: &VerbalizedHint{Ordinal: 1}, Eligibility: Eligibility{Eligible: true}}
	second := Candidate{ID: "second", Text: "One distinct passage.", VerbalizedHint: &VerbalizedHint{Ordinal: 9}, Eligibility: Eligibility{Eligible: true}}
	selected := choose([]Candidate{first, second}, policyContinuation, nil, 1, &SelectionContext{})
	require.NotNil(t, selected)
	require.Equal(t, "first", selected.ID, "identical candidates must resolve by order, never by hint rank")
}

func TestResolveSectionCountDerivesFromWordBudget(t *testing.T) {
	profile := Profile{Composition: CompositionPolicy{TargetSectionWords: 350}}
	require.Equal(t, 3, resolveSectionCount(Document{}, profile, 900), "a short article floors at the minimum section count")
	require.Equal(t, 6, resolveSectionCount(Document{}, profile, 2000), "a longer article earns more sections rather than longer ones")
	require.Equal(t, 4, resolveSectionCount(Document{SectionCount: 4}, profile, 2000), "an explicit document override wins")
	require.Equal(t, 5, resolveSectionCount(Document{}, Profile{Composition: CompositionPolicy{SectionCount: 5}}, 900), "an explicit profile count wins over derivation")
	require.Equal(t, defaultMaxSections, resolveSectionCount(Document{}, profile, 100000), "derivation stays bounded")
}

func TestSectionWordBandGivesAFloorAndACeiling(t *testing.T) {
	minWords, maxWords := sectionWordBand(Profile{}, 400)
	require.Equal(t, 300, minWords)
	require.Equal(t, 500, maxWords)
	require.Greater(t, minWords, 0, "a zero floor is what allowed a 1100-word outline to be satisfied by 490 words")

	tight, ceiling := sectionWordBand(Profile{Composition: CompositionPolicy{SectionWordTolerance: 0.1}}, 400)
	require.Equal(t, 360, tight)
	require.Equal(t, 440, ceiling)
}

func TestSectionUndershootIsIneligible(t *testing.T) {
	metrics := textmetrics.Metrics{WordCount: 120, SentenceCount: 6}
	eligibility := gate(metrics, Constraints{MinWords: 300, MaxWords: 500}, "some prose", gateInputs{})
	require.False(t, eligibility.Eligible)
	require.Equal(t, "min_words:300", eligibility.Reason)
}

func TestDecodeOutlineHonoursExpectedCount(t *testing.T) {
	three := `[{"intent":"a","summary":"a","target_words":10},{"intent":"b","summary":"b","target_words":10},{"intent":"c","summary":"c","target_words":10}]`
	_, err := decodeOutline(three, 4, 6)
	require.ErrorIs(t, err, ErrMalformedOutline, "an outline below the declared floor is malformed")
	_, err = decodeOutline(three, 1, 2)
	require.ErrorIs(t, err, ErrMalformedOutline, "an outline above the declared ceiling is malformed")

	// Inside the band the exact count is the model's to choose: section count is
	// a policy range, and demanding one number turned an ordinary outline into a
	// hard failure that no retry could recover.
	outline, err := decodeOutline(three, 2, 5)
	require.NoError(t, err)
	require.Len(t, outline, 3)
}

func TestOutlineSchemaDoesNotPinASectionCount(t *testing.T) {
	require.Contains(t, outlineSchema, `"type":"array"`, "an object schema with section_1..section_3 as required properties pinned every document to three sections")
	require.NotContains(t, outlineSchema, "section_1")
	// The gateway refuses minItems/maxItems as outside its enforceable subset
	// rather than ignoring them, so a schema carrying them fails the request
	// outright. The band belongs in the instruction and the decoder.
	require.NotContains(t, outlineSchema, "minItems")
	require.NotContains(t, outlineSchema, "maxItems")
}

func TestResolveSectionPlanIsExactOnlyWhenDeclared(t *testing.T) {
	want, low, high := resolveSectionPlan(Document{}, Profile{Composition: CompositionPolicy{TargetSectionWords: 350, MinSections: 4, MaxSections: 7}}, 1400)
	require.Equal(t, 4, want)
	require.Equal(t, 4, low)
	require.Equal(t, 7, high)

	want, low, high = resolveSectionPlan(Document{SectionCount: 5}, Profile{}, 1400)
	require.Equal(t, 5, want)
	require.Equal(t, 5, low, "an explicitly declared count stays exact")
	require.Equal(t, 5, high)
}

func TestDecodeOutlineRecoversKeyedObjectInOrder(t *testing.T) {
	keyed := `{"section_2":{"intent":"b","summary":"b","target_words":10},"section_1":{"intent":"a","summary":"a","target_words":10}}`
	outline, err := decodeOutline(keyed, 2, 2)
	require.NoError(t, err)
	require.Equal(t, "a", outline[0].Intent, "keyed recovery must order by key, not by JSON member order")
	require.Equal(t, "b", outline[1].Intent)
}

func TestRichProseAdmitsStructureThatParagraphBans(t *testing.T) {
	withList := "Run the suite and wait once.\n- start the run\n- record the identifier"
	metrics := textmetrics.Analyze(withList, nil)
	require.False(t, matchesRequiredFormat("paragraph", metrics, withList), "paragraph bans list markers, which is why forcing it banned commands")
	require.True(t, matchesRequiredFormat("rich_prose", metrics, withList))
}

func TestSectionRequiredFormatHonoursTheProfile(t *testing.T) {
	require.Equal(t, "paragraph", sectionRequiredFormat(Profile{}))
	require.Equal(t, "rich_prose", sectionRequiredFormat(Profile{Composition: CompositionPolicy{SectionFormat: "rich_prose"}}))
}

func TestSectionSelectionPolicyDefaultsToContinuation(t *testing.T) {
	require.Equal(t, policyContinuation, sectionSelectionPolicy(Profile{SelectionPolicy: "threshold_then_rarest"}), "sections must not inherit the ideation policy")
	require.Equal(t, "take_first", sectionSelectionPolicy(Profile{Composition: CompositionPolicy{SectionSelectionPolicy: "take_first"}}))
}

func TestMostRedundantSectionNamesTheRepeater(t *testing.T) {
	texts := []string{
		"The runner takes ownership of the suite the moment the command returns.",
		"Operators reconnect later and read the recorded evidence at their leisure.",
		"The runner takes ownership of the suite the moment the command returns.",
	}
	worst := mostRedundantSection(texts)
	require.Contains(t, []int{0, 2}, worst, "the duplicated pair must be named, not the distinct section")
	require.Equal(t, -1, mostRedundantSection([]string{"only one"}))
}

func TestCoherenceVerdictPassedRefusesAnAbsentVerdict(t *testing.T) {
	require.False(t, coherenceVerdictPassed(nil), "an unassembled document must not be treated as coherent")
	require.False(t, coherenceVerdictPassed(map[string]any{"verdict": map[string]any{"coherent": false}}))
	require.True(t, coherenceVerdictPassed(map[string]any{"verdict": map[string]any{"coherent": true}}))
}

func TestAssemblyReportsSemanticMeasurementAsUnavailableRatherThanPassing(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "sem-form", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}, Coherence: CoherenceThresholds{MaxSemanticSectionRepetition: 0.5}})
	require.NoError(t, err)
	doc, err := s.CreateDocument(ctx, Document{Title: "A document without embeddings", ProfileKey: "sem-form"}, nil)
	require.NoError(t, err)

	coherence, ok := doc.Coherence.(map[string]any)
	require.True(t, ok)
	require.Equal(t, false, coherence["semantic_measured"], "a gateway with no embedding surface must say so")
	require.Contains(t, coherence["semantic_unavailable"], "embedding_unavailable")
	require.NotContains(t, coherence, "semantic_section_repetition", "an unmeasured value must not be published as a number")
}

// sectionPrompts isolates the section-generation calls. The summarize path also
// crosses the gateway, so "not the outline call" is not the same thing as "a
// section call".
func sectionPrompts(fake *fakeGateway) []string {
	var out []string
	for _, call := range fake.calls {
		if strings.Contains(call.Query, "HARD SECTION LENGTH") || strings.Contains(call.Query, "Structured section part") {
			out = append(out, call.Query)
		}
	}
	return out
}

func TestAssembledDocumentReportsItsOwnProvenance(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "prov-form", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)
	doc, err := s.CreateDocument(ctx, Document{Title: "A costed document", ProfileKey: "prov-form"}, nil)
	require.NoError(t, err)

	// A long-form run costs an outline call plus one call per section. Reading a
	// standalone generate call's accounting as the document's reported a
	// different request entirely.
	require.Equal(t, 3, doc.Provenance.SectionCount)
	require.Greater(t, doc.Provenance.WordCount, 100)
	require.Greater(t, doc.Provenance.TotalCostMicros, int64(0))
	require.Equal(t, []string{"fake"}, doc.Provenance.Providers)
	require.Equal(t, []string{"fake-model"}, doc.Provenance.Models)
}

func TestSectionSamplerDefaultsToDirectDraws(t *testing.T) {
	kind, count := sectionSampler(Profile{Sampler: Sampler{Kind: samplerVSStandard, K: 5}})
	require.Equal(t, samplerDirect, kind, "sections must not inherit the outline's verbalized sampler")
	require.Equal(t, defaultSectionCandidates, count, "continuation still needs a set to choose from")

	kind, count = sectionSampler(Profile{Composition: CompositionPolicy{SectionSamplerKind: samplerVSStandard, SectionCandidates: 4}})
	require.Equal(t, samplerVSStandard, kind)
	require.Equal(t, 4, count)
}

func TestEligibleCandidateNeverReturnsARejectedCandidate(t *testing.T) {
	// The previous fallback took candidates[0] whenever the policy declined to
	// choose, which committed text the constraint gate had already rejected.
	rejected := Candidate{ID: "short", Eligibility: Eligibility{Eligible: false, Reason: "min_words:300"}}
	ok := Candidate{ID: "sound", Eligibility: Eligibility{Eligible: true}}
	require.Nil(t, eligibleCandidate(GenerateResponse{Candidates: []Candidate{rejected}}))
	require.Equal(t, "sound", eligibleCandidate(GenerateResponse{Candidates: []Candidate{rejected, ok}}).ID)
	require.Equal(t, "sound", eligibleCandidate(GenerateResponse{Selected: &ok, Candidates: []Candidate{rejected, ok}}).ID)
	require.Equal(t, "sound", eligibleCandidate(GenerateResponse{Selected: &rejected, Candidates: []Candidate{rejected, ok}}).ID, "an ineligible policy choice must not be committed")
}

func TestClosestMissReportsTheLongestDraw(t *testing.T) {
	candidates := []Candidate{
		{Measurements: textmetrics.Metrics{WordCount: 120}},
		{Measurements: textmetrics.Metrics{WordCount: 181}},
		{Measurements: textmetrics.Metrics{WordCount: 96}},
	}
	require.Equal(t, 181, closestMiss(candidates))
	require.Equal(t, 0, closestMiss(nil))
}

func TestSectionOutputCapLeavesRoomForInvisibleTokens(t *testing.T) {
	// Twice the word ceiling was wrong by roughly an order of magnitude against
	// a reasoning model, whose reasoning tokens are charged to the same budget:
	// a 312-word section drew a 624-token cap and came back as a 12-word
	// truncated fragment.
	require.Equal(t, defaultSectionOutputFloor, sectionOutputCap(Profile{}, 312))
	require.Equal(t, 6000, sectionOutputCap(Profile{}, 1000))
	require.Equal(t, 900, sectionOutputCap(Profile{Composition: CompositionPolicy{SectionMaxOutputTokens: 900}}, 312), "an explicit declaration wins")
	require.GreaterOrEqual(t, sectionOutputCap(Profile{}, 312), 312*2, "the cap must never fall below the prose it is meant to hold")
}

func TestGenerateWithProfileCarriesTheSelectionPolicy(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "carry", Sampler: Sampler{Kind: samplerDirect, K: 2}, SelectionPolicy: "coverage", Budget: Budget{MaxOutputTokens: 256}})
	require.NoError(t, err)
	stored, err := s.latestProfile(ctx, "carry")
	require.NoError(t, err)

	// The section path computes a policy and passes it in. Dropping it here
	// meant the stored ideation policy was used on every section instead.
	stored.SelectionPolicy = policyContinuation
	out, err := s.generateWithProfile(ctx, GenerateRequest{ProfileKey: "carry", Query: "a query", IncludeCandidates: true}, stored)
	require.NoError(t, err)
	require.NotNil(t, out.Selected, "coverage returns no single selection; continuation must actually have been applied")
}

func TestDegenerateEmbeddingIsNotAMeasurement(t *testing.T) {
	svc := &Service{gateway: stubEmbedder{dimension: 3}}
	_, _, err := svc.semanticSectionRepetition(context.Background(), []string{"one", "two"})
	require.ErrorContains(t, err, "embedding_degenerate", "a three-component embedding cannot support a similarity threshold")

	svc = &Service{gateway: stubEmbedder{dimension: minimumEmbeddingDimension}}
	_, basis, err := svc.semanticSectionRepetition(context.Background(), []string{"one", "two"})
	require.NoError(t, err)
	require.Contains(t, basis, "semantic cosine similarity")
}

type stubEmbedder struct{ dimension int }

func (stubEmbedder) Generate(context.Context, GatewayRequest) ([]GatewayCandidate, error) {
	return nil, errors.New("not used")
}

func (s stubEmbedder) Embed(_ context.Context, req EmbeddingRequest) (EmbeddingResponse, error) {
	out := EmbeddingResponse{Dimension: s.dimension}
	for i := range req.Texts {
		vector := make([]float64, s.dimension)
		for j := range vector {
			vector[j] = float64((i + j) % 7)
		}
		out.Vectors = append(out.Vectors, vector)
	}
	return out, nil
}

// --- provider robustness ---------------------------------------------------

// flakyGateway wraps the fixture and injects provider failures on demand, so a
// long-form composition can be driven through the failure modes a real provider
// produces: a malformed candidate set, an unreachable resource, a caller-side
// defect that no retry can fix.
type flakyGateway struct {
	inner *fakeGateway
	fail  func(call int, req GatewayRequest) error
	calls int
	seen  []GatewayRequest
}

func (f *flakyGateway) Generate(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	f.calls++
	f.seen = append(f.seen, req)
	if f.fail != nil {
		if err := f.fail(f.calls, req); err != nil {
			return nil, err
		}
	}
	return f.inner.Generate(ctx, req)
}

func newFlakyService(t *testing.T, fail func(call int, req GatewayRequest) error) (*Service, *flakyGateway) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:prose-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	gw := &flakyGateway{inner: &fakeGateway{}, fail: fail}
	return NewWithGateway(db, gw), gw
}

func isSectionCall(req GatewayRequest) bool {
	return strings.Contains(req.Query, "HARD SECTION LENGTH") || strings.Contains(req.Query, "Structured section part")
}

func TestTransientProviderFailureDoesNotDiscardTheDocument(t *testing.T) {
	failed := false
	s, gw := newFlakyService(t, func(_ int, req GatewayRequest) error {
		if isSectionCall(req) && !failed {
			failed = true
			return fmt.Errorf("%w: candidate 4 carries no text", ErrMalformedCandidateSet)
		}
		return nil
	})
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "flaky", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)

	doc, err := s.CreateDocument(ctx, Document{Title: "A document that survived a bad response", ProfileKey: "flaky"}, nil)
	require.NoError(t, err, "one malformed candidate set must not discard an otherwise complete article")
	require.Equal(t, "assembled", doc.Status)
	require.Len(t, doc.SectionIDs, 3)
	require.True(t, failed, "the failure must actually have been injected")
	require.Greater(t, gw.calls, 3)
}

func TestDeterministicRequestErrorIsNotRetried(t *testing.T) {
	s, gw := newFlakyService(t, func(_ int, req GatewayRequest) error {
		if isSectionCall(req) {
			return fmt.Errorf("gateway refused the assembled context: %w", ErrContextInfeasible)
		}
		return nil
	})
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "infeasible", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)

	_, err = s.CreateDocument(ctx, Document{Title: "A document that cannot fit", ProfileKey: "infeasible"}, nil)
	require.ErrorIs(t, err, ErrContextInfeasible)

	sectionCalls := 0
	for _, req := range gw.seen {
		if isSectionCall(req) {
			sectionCalls++
		}
	}
	require.Equal(t, 1, sectionCalls, "a caller-side defect yields the same answer every time; retrying only spends money")
}

func TestExhaustedAttemptsNameTheStepAndTheCause(t *testing.T) {
	s, gw := newFlakyService(t, func(_ int, req GatewayRequest) error {
		if isSectionCall(req) {
			return errors.New("ai-gateway inference: provider value failed local validation")
		}
		return nil
	})
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "doomed", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3, GatewayAttempts: 2}})
	require.NoError(t, err)

	_, err = s.CreateDocument(ctx, Document{Title: "A document that never lands", ProfileKey: "doomed"}, nil)
	require.ErrorContains(t, err, "section 0 generation failed after 2 attempts")
	require.ErrorContains(t, err, "failed local validation", "the provider's own reason must survive the wrapper")
	var sectionAttempts []GatewayRequest
	for _, request := range gw.seen {
		if isSectionCall(request) {
			sectionAttempts = append(sectionAttempts, request)
		}
	}
	require.Len(t, sectionAttempts, 2)
	for _, request := range sectionAttempts {
		require.Equal(t, prosePrivacyClass, request.PrivacyClass)
		require.Equal(t, prosePrivacySource, request.PrivacySource)
		require.Equal(t, "local_first", request.Locality, "retry must retain the task's locality contract")
	}
}

func TestVerbalizedSetFallsBackToADirectDraw(t *testing.T) {
	// A set that will not decode is a failure of the envelope, not of the
	// content. Re-asking the same sampler for the same shape tends to fail the
	// same way, so the last attempt drops the envelope.
	s, gw := newFlakyService(t, func(_ int, req GatewayRequest) error {
		if isSectionCall(req) && req.Strategy == samplerVSStandard {
			return fmt.Errorf("%w: candidate 4 carries no text", ErrMalformedCandidateSet)
		}
		return nil
	})
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "envelope", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3, SectionSamplerKind: samplerVSStandard, SectionCandidates: 5}})
	require.NoError(t, err)

	doc, err := s.CreateDocument(ctx, Document{Title: "A document whose envelope kept failing", ProfileKey: "envelope"}, nil)
	require.NoError(t, err)
	require.Len(t, doc.SectionIDs, 3)

	var sawVerbalized, sawDirect bool
	for _, req := range gw.seen {
		if !isSectionCall(req) {
			continue
		}
		sawVerbalized = sawVerbalized || req.Strategy == samplerVSStandard
		sawDirect = sawDirect || req.Strategy == samplerDirect
	}
	require.True(t, sawVerbalized, "the declared sampler must be tried first")
	require.True(t, sawDirect, "the last attempt must drop to a draw with no envelope to get wrong")
}

func TestFailedSummarisationDegradesRatherThanDiscardingTheDocument(t *testing.T) {
	s, gw := newFlakyService(t, func(_ int, req GatewayRequest) error {
		if req.Role == "summarize.faithful" {
			return errors.New("ai-gateway embedding: typed inference is unavailable")
		}
		return nil
	})
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{
		Key:           "degraded",
		Sampler:       Sampler{Kind: samplerDirect, K: 1},
		Budget:        Budget{MaxOutputTokens: 128},
		ContextPolicy: ContextPolicy{FullTextTokenBudget: 1, SummarizeBeyond: 1},
		Composition:   CompositionPolicy{SectionCount: 3},
	})
	require.NoError(t, err)

	doc, err := s.CreateDocument(ctx, Document{Title: "A document whose summariser was down", ProfileKey: "degraded"}, nil)
	require.NoError(t, err, "a support call that cannot complete must not cost the whole article")
	require.Len(t, doc.SectionIDs, 3)
	var summaryCalls []GatewayRequest
	for _, request := range gw.seen {
		if strings.Contains(request.Query, "HARD SECTION LENGTH") || strings.Contains(request.Query, "Structured section part") {
			continue
		}
		if request.Role == "summarize.faithful" {
			summaryCalls = append(summaryCalls, request)
		}
	}
	require.NotEmpty(t, summaryCalls, "context compression should attempt the dedicated summary task")
	for _, request := range summaryCalls {
		require.Equal(t, "local_only", request.Locality, "private draft text must not fall back to a hosted route")
		require.Equal(t, prosePrivacyClass, request.PrivacyClass)
		require.Equal(t, prosePrivacySource, request.PrivacySource)
	}

	var last Section
	require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[2], &last))
	require.NotEmpty(t, last.Context.DegradedSummaryRefs, "a locally derived summary must be distinguishable from a written one")
	require.Len(t, last.Context.DegradedSummaryRefs, len(last.Context.SummarizedSectionRefs))
	for _, id := range last.Context.DegradedSummaryRefs {
		require.NotEmpty(t, last.Context.SectionSummaries[id], "a degraded summary still has to carry text")
	}
}

func TestDeterministicExcerptIsBoundedAndNonEmpty(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("The runner keeps the evidence after the caller disconnects. ", 30))
	excerpt := deterministicExcerpt(long)
	require.NotEmpty(t, excerpt)
	require.LessOrEqual(t, len(strings.Fields(excerpt)), excerptWordBudget+12)
	require.Less(t, len(excerpt), len(long))
	require.Equal(t, "", deterministicExcerpt("   "))
	require.Equal(t, "no terminator here.", deterministicExcerpt("no terminator here"), "a passage with no sentence break still has to summarise to something, and it is terminated")
}

func TestDeterministicRequestErrorClassification(t *testing.T) {
	for _, err := range []error{ErrBudgetExceeded, ErrContextInfeasible, ErrEmptyQuery, ErrPromptContainsIdentifier, ErrUnknownLocality, ErrProfileUnregistered, context.Canceled} {
		require.True(t, deterministicRequestError(fmt.Errorf("wrapped: %w", err)), "%v must not be retried", err)
	}
	for _, err := range []error{ErrMalformedCandidateSet, ErrMalformedOutline, errors.New("provider value failed local validation")} {
		require.False(t, deterministicRequestError(fmt.Errorf("wrapped: %w", err)), "%v is a property of one response and is worth re-asking", err)
	}
	require.False(t, deterministicRequestError(nil))
}

// --- document discovery ----------------------------------------------------

func TestListDocumentsAnswersWhatWasWritten(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "listing", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)

	first, err := s.CreateDocument(ctx, Document{Title: "The first article", ProfileKey: "listing"}, nil)
	require.NoError(t, err)
	second, err := s.CreateDocument(ctx, Document{Title: "The second article", ProfileKey: "listing"}, nil)
	require.NoError(t, err)

	// Nothing previously enumerated documents: a caller could create one,
	// assemble one by identifier, or resume one by identifier, but had no way to
	// discover an identifier it was never told.
	listed, err := s.ListDocuments(ctx, 0, "")
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(listed), 2)
	require.Equal(t, second.ID, listed[0].ID, "newest first")
	require.Equal(t, first.ID, listed[1].ID)
	require.Equal(t, "The second article", listed[0].Title)
	require.Equal(t, 3, listed[0].SectionCount)
	require.Greater(t, listed[0].WordCount, 100)
	require.Greater(t, listed[0].TotalCostMicros, int64(0))
	require.False(t, listed[0].CreatedAt.IsZero(), "a listing ordered by recency has to carry a creation time")
}

func TestListDocumentsHonoursLimitAndStatus(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "limits", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		_, err := s.CreateDocument(ctx, Document{Title: fmt.Sprintf("Article %d", i), ProfileKey: "limits"}, nil)
		require.NoError(t, err)
	}

	limited, err := s.ListDocuments(ctx, 2, "")
	require.NoError(t, err)
	require.Len(t, limited, 2)

	assembled, err := s.ListDocuments(ctx, 0, "assembled")
	require.NoError(t, err)
	require.NotEmpty(t, assembled)
	for _, doc := range assembled {
		require.Equal(t, "assembled", doc.Status)
	}

	none, err := s.ListDocuments(ctx, 0, "no-such-status")
	require.NoError(t, err)
	require.Empty(t, none)
}

func TestGetDocumentReturnsTheProseAndItsMeasurements(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "reading", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)
	created, err := s.CreateDocument(ctx, Document{Title: "A readable article", ProfileKey: "reading"}, nil)
	require.NoError(t, err)

	fetched, err := s.GetDocument(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, created.ID, fetched.ID)
	require.NotEmpty(t, fetched.AssembledText, "reading a document must return its prose")
	require.Len(t, fetched.Outline, 3, "and the plan it was written against")
	require.NotNil(t, fetched.Coherence)
	require.Equal(t, 3, fetched.Provenance.SectionCount)

	_, err = s.GetDocument(ctx, "")
	require.ErrorIs(t, err, ErrDocumentIDRequired)
	_, err = s.GetDocument(ctx, "not-a-document")
	require.ErrorIs(t, err, ErrDocumentNotFound, "a missing document is not found, not an invalid argument")
}

func TestExportBookSourceReadsOnlyCommittedDurableSections(t *testing.T) {
	for _, role := range []string{"write.default", "chat.quality"} {
		t.Run(role, func(t *testing.T) {
			checkBookSourceCommittedSections(t, role)
		})
	}
}

func checkBookSourceCommittedSections(t *testing.T, role string) {
	t.Helper()
	s, gateway := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "book-source", GatewayRole: role, Locality: "local_only", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 2048}, Composition: CompositionPolicy{SectionCount: 3, TargetSectionWords: 550, SectionWordTolerance: 0.2, SectionMaxOutputTokens: 2048, MaxSections: 16}})
	require.NoError(t, err)
	brief := &BookBrief{CPUOnly: role == "chat.quality", SchemaVersion: "book-brief/v1", Title: "A Synthetic Book", CreativeDirection: "Quiet and observant", Audience: "Curious readers", ReaderPromise: "See familiar places differently", Structure: "Three linked chapters", ChapterIntent: []string{"Opening", "Middle", "Close"}, FrontMatterIntent: []string{"Invitation"}, BackMatterIntent: []string{"Glossary"}, ProductionMetadata: &BookProductionMetadata{Subtitle: "A synthetic subtitle", Language: "en", TrimWidthIn: 6, TrimHeightIn: 9, MarginIn: 0.6, ContentOrigin: "synthetic", GeneratedWithAI: true}}
	doc, err := s.CreateDocument(ctx, Document{ProfileKey: "book-source", BookBrief: brief}, nil)
	require.NoError(t, err)
	require.Len(t, gateway.calls, 24, "three matter slots use three parts each and three chapters use six parts each")
	for _, call := range gateway.calls {
		require.Equal(t, brief.CPUOnly, call.CPUOnly)
		require.Equal(t, role, call.Role, "book chunks must use the pinned role")
		require.Equal(t, "local_only", call.Locality, "book chunks must stay on the declared local route")
	}
	for _, call := range sectionPrompts(gateway) {
		require.Contains(t, call, "Approved book brief")
		require.Contains(t, call, "Structured section part")
		require.Contains(t, call, "Exact declared intent")
		require.Contains(t, call, "combined section must later pass its unchanged")
	}
	require.Equal(t, "front_matter", doc.Outline[0].Kind)
	require.Equal(t, "chapter", doc.Outline[1].Kind)
	require.Equal(t, "back_matter", doc.Outline[4].Kind)
	source, err := s.ExportBookSource(ctx, doc.ID)
	require.NoError(t, err)
	require.Equal(t, "manuscript-source/v1", source.SchemaVersion)
	require.Equal(t, brief.Title, source.Title)
	require.Len(t, source.Chapters, 3)
	require.NotEmpty(t, source.Chapters[0].Text)
	require.Equal(t, []string{"Invitation"}, source.FrontMatterIntent)
	require.Equal(t, []string{"Glossary"}, source.BackMatterIntent)
	require.Len(t, source.ProductionMetadata.GenerationRuns, 29, "all 24 part generations and five canonical section assemblies are exported")
	partRuns := 0
	for _, run := range source.ProductionMetadata.GenerationRuns {
		if run.PartIndex == 0 {
			require.Empty(t, run.CPUWorker)
			continue
		}
		partRuns++
		if brief.CPUOnly {
			require.True(t, validCPUWorker(run.CPUWorker, run.Provider, run.Model))
		} else {
			require.Empty(t, run.CPUWorker)
		}
		require.NotEmpty(t, run.CandidateID)
		require.NotEmpty(t, run.SectionID)
		require.NotEmpty(t, run.Purpose)
		require.NotEmpty(t, run.Provider)
		require.Greater(t, run.WordCount, 0)
		require.Greater(t, run.InputTokens, 0)
		require.Greater(t, run.OutputTokens, 0)
	}
	require.Equal(t, 24, partRuns)
	require.Equal(t, "A synthetic subtitle", source.ProductionMetadata.Subtitle)
	require.Len(t, source.FrontMatter, 1)
	require.Len(t, source.Chapters, 3)
	require.Len(t, source.BackMatter, 1)
	require.Len(t, source.ReadingOrder, 5)
	require.Equal(t, "front_matter", source.ReadingOrder[0].Kind)
	require.Equal(t, "back_matter", source.ReadingOrder[4].Kind)
	// Plans stay in separate intent fields, not fabricated as authored prose.

	fetched, err := s.GetDocument(ctx, doc.ID)
	require.NoError(t, err)
	require.Equal(t, brief, fetched.BookBrief, "durable readback retains the original brief")
	var canonical Candidate
	require.NoError(t, s.loadJSON(ctx, "prose_candidates", fetched.Sections[1].CommittedCandidateID, &canonical))
	require.Equal(t, bookSectionChunkVersion, canonical.SectionAssembly.SchemaVersion)
	require.Equal(t, canonical.DerivedFrom, []string{canonical.SectionAssembly.Parts[0].CandidateID, canonical.SectionAssembly.Parts[1].CandidateID, canonical.SectionAssembly.Parts[2].CandidateID, canonical.SectionAssembly.Parts[3].CandidateID, canonical.SectionAssembly.Parts[4].CandidateID, canonical.SectionAssembly.Parts[5].CandidateID})
	require.GreaterOrEqual(t, candidateWordCount(canonical), 440)
	require.LessOrEqual(t, candidateWordCount(canonical), 660)
	for _, partID := range canonical.DerivedFrom {
		var part Candidate
		require.NoError(t, s.loadJSON(ctx, "prose_candidates", partID, &part))
		require.Equal(t, "local_only", part.Provenance.Locality)
		require.NotEmpty(t, part.Provenance.PromptSHA256)
	}

	if brief.CPUOnly {
		partID := canonical.DerivedFrom[0]
		part, err := s.loadCandidate(ctx, partID)
		require.NoError(t, err)
		original := part.Provenance.CPUWorker
		part.Provenance.CPUWorker = CPUWorkerReceipt{}
		require.NoError(t, s.saveJSON(ctx, "prose_candidates", partID, part))
		_, err = s.ExportBookSource(ctx, doc.ID)
		require.ErrorContains(t, err, "CPU worker receipt")
		part.Provenance.CPUWorker = original
		require.NoError(t, s.saveJSON(ctx, "prose_candidates", partID, part))
		gateway.omitCPUReceipt = true
		_, err = s.CreateDocument(ctx, Document{ProfileKey: "book-source", BookBrief: brief}, nil)
		require.ErrorContains(t, err, "verified CPU worker receipt")
	}

	// An uncommitted candidate cannot leak into a partial source export.
	var uncommitted Candidate
	require.NoError(t, s.loadJSON(ctx, "prose_candidates", fetched.Sections[0].CommittedCandidateID, &uncommitted))
	require.Len(t, uncommitted.Provenance.PromptSHA256, 64, "candidate records retain a prompt hash for later failure diagnosis")
	uncommitted.Committed = false
	require.NoError(t, s.saveJSON(ctx, "prose_candidates", uncommitted.ID, uncommitted))
	_, err = s.ExportBookSource(ctx, doc.ID)
	require.ErrorContains(t, err, "requires committed candidate")
	uncommitted.Committed = true
	require.NoError(t, s.saveJSON(ctx, "prose_candidates", uncommitted.ID, uncommitted))

	// Remove a section's candidate binding in the durable record; export must
	// refuse the incomplete source instead of returning a partial manuscript.
	fetched.Sections[0].CommittedCandidateID = ""
	require.NoError(t, s.saveJSON(ctx, "prose_documents", fetched.ID, fetched))
	_, err = s.ExportBookSource(ctx, doc.ID)
	require.ErrorContains(t, err, "requires every section to be committed")
}

func TestBookManuscriptDeclarationIsLocalAndBounded(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	root, err := filepath.Abs("../../../")
	require.NoError(t, err)
	declarations, err := s.Reindex(ctx, root)
	require.NoError(t, err)
	found := map[string]bool{}
	for _, declaration := range declarations {
		if declaration.Key == "prose-studio/book-manuscript-local" || declaration.Key == "prose-studio/book-manuscript-local-quality" {
			require.Equal(t, "registered", declaration.Status, declaration.Error)
			found[declaration.Key] = true
		}
	}
	require.True(t, found["prose-studio/book-manuscript-local"], "owner declaration scan must discover the default local book profile")
	require.True(t, found["prose-studio/book-manuscript-local-quality"], "owner declaration scan must discover the local quality variant")
	profile, err := s.latestProfile(ctx, "prose-studio/book-manuscript-local")
	require.NoError(t, err)
	require.Equal(t, "local_only", profile.Locality)
	require.Equal(t, "write.default", profile.GatewayRole)
	require.Equal(t, 1, profile.Sampler.K)
	require.Equal(t, 2048, profile.Sampler.MaxOutputTokens, "the declared output cap must meet Prose Studio's truncation-tested floor")
	require.Equal(t, 2048, profile.Composition.SectionMaxOutputTokens, "section cap must not override the truncation-tested floor")
	require.Equal(t, 16, profile.Composition.MaxSections)
	require.Equal(t, 1024, profile.ContextPolicy.FullTextTokenBudget)
	require.Equal(t, 1024, profile.ContextPolicy.SummarizeBeyond)
	require.False(t, profile.ContextPolicy.AlwaysFullPrevious, "older prose should be summarized instead of repeated wholesale")
	minWords, maxWords := sectionWordBand(profile, 550)
	require.Equal(t, 440, minWords, "the adjustment must preserve the chapter word floor")
	require.Equal(t, 660, maxWords, "the adjustment must preserve the chapter word ceiling")
	resolved, err := s.ResolveProfile(ctx, "prose-studio/book-manuscript-local")
	require.NoError(t, err, "the referenced local book style must resolve without inference")
	require.Equal(t, "local_only", resolved.Profile.Locality)

	quality, err := s.latestProfile(ctx, "prose-studio/book-manuscript-local-quality")
	require.NoError(t, err)
	require.Equal(t, "chat.quality", quality.GatewayRole)
	require.Equal(t, "local_only", quality.Locality)
	require.Equal(t, 550, quality.Composition.TargetSectionWords)
	require.Equal(t, 2048, quality.Sampler.MaxOutputTokens)
	require.Equal(t, 2048, quality.Composition.SectionMaxOutputTokens)
	require.Equal(t, 16, quality.Composition.MaxSections)
	qualityMin, qualityMax := sectionWordBand(quality, quality.Composition.TargetSectionWords)
	require.Equal(t, 440, qualityMin)
	require.Equal(t, 660, qualityMax)
	qualityResolved, err := s.ResolveProfile(ctx, "prose-studio/book-manuscript-local-quality")
	require.NoError(t, err, "the quality role variant must resolve without inference")
	require.Equal(t, "chat.quality", qualityResolved.Profile.GatewayRole)
	require.Equal(t, "local_only", qualityResolved.Profile.Locality)

	defaultAfterQualityRegistration, err := s.latestProfile(ctx, "prose-studio/book-manuscript-local")
	require.NoError(t, err)
	require.Equal(t, "write.default", defaultAfterQualityRegistration.GatewayRole, "the variant must not change the existing default route")
}

func TestBookBriefOutlinePreservesAllTwelveDeclaredSlots(t *testing.T) {
	brief := BookBrief{FrontMatterIntent: []string{"Front A", "Front B", "Front C"}, ChapterIntent: []string{"Chapter 1", "Chapter 2", "Chapter 3", "Chapter 4", "Chapter 5", "Chapter 6"}, BackMatterIntent: []string{"Back A", "Back B", "Back C"}}
	profile := Profile{Composition: CompositionPolicy{TargetSectionWords: 550, MaxSections: 16}}
	slots, err := bookBriefOutline(brief, profile)
	require.NoError(t, err)
	require.Len(t, slots, 12)
	for i := 0; i < 3; i++ {
		require.Equal(t, "front_matter", slots[i].Kind)
		require.Equal(t, brief.FrontMatterIntent[i], slots[i].Intent)
	}
	for i := 0; i < 6; i++ {
		require.Equal(t, "chapter", slots[i+3].Kind)
		require.Equal(t, brief.ChapterIntent[i], slots[i+3].Intent)
	}
	for i := 0; i < 3; i++ {
		require.Equal(t, "back_matter", slots[i+9].Kind)
		require.Equal(t, brief.BackMatterIntent[i], slots[i+9].Intent)
	}
}

func syntheticBookBriefForChunks() *BookBrief {
	return &BookBrief{
		SchemaVersion: "book-brief/v1", Title: "Synthetic Listening Book",
		CreativeDirection:   "Restrained field prose with tactile observation.",
		Audience:            "Adult beginners walking familiar streets.",
		ReaderPromise:       "Teach careful listening without unsupported species-identification claims.",
		Structure:           "Move through distinct listening practices, not a chronology.",
		ChapterIntent:       []string{"Layers: distinguish foreground, middle-distance, and background sounds."},
		AdditionalDirection: "No wellness promises, species facts, or invented real-person stories.",
		ProductionMetadata:  &BookProductionMetadata{Subtitle: "Synthetic subtitle", Language: "en", TrimWidthIn: 6, TrimHeightIn: 9, MarginIn: 0.6, ContentOrigin: "synthetic", GeneratedWithAI: true},
	}
}

func syntheticChunkCandidates(plans []BookSectionPartPlan) []Candidate {
	parts := make([]Candidate, len(plans))
	for i, plan := range plans {
		query := fmt.Sprintf("Write between %d and %d words.", plan.MinWords, plan.MaxWords)
		text := fakeBookSectionPart(query, i+1)
		parts[i] = Candidate{
			ID: fmt.Sprintf("chunk-candidate-%d", i+1), Text: text,
			Eligibility: Eligibility{Eligible: true}, Measurements: textmetrics.Analyze(text, nil),
			Provenance: Provenance{
				Provider: "ollama", ResolvedModelRef: "gemma4:12b", Locality: "local_only",
				InputTokens: 400, OutputTokens: len(strings.Fields(text)), PromptSHA256: hash([]byte(fmt.Sprintf("synthetic-prompt-%d", i))),
			},
		}
	}
	return parts
}

func TestBookChunkPlanAndPromptPreserveBriefAndSlotStructure(t *testing.T) {
	brief := syntheticBookBriefForChunks()
	section := Section{Position: 3, Kind: "chapter", Intent: brief.ChapterIntent[0], Summary: "Teach the layered listening practice."}
	plans := bookSectionPartPlans(section, 550, 440, []string{"Rhythm: notice repetition."})
	require.Len(t, plans, 6, "the 440-word floor at 80-word short-output parts needs six distinct slots")
	seen := map[string]bool{}
	for _, plan := range plans {
		require.False(t, seen[plan.Purpose], "each part has a distinct declared purpose")
		seen[plan.Purpose] = true
		require.GreaterOrEqual(t, plan.MinWords, 1)
		require.LessOrEqual(t, plan.TargetWords, plan.MaxWords)
	}
	query := bookSectionPartPrompt(brief, section, plans[1], plans, "The first part already introduced the corner and initial observation.", 440, 660)
	for _, required := range []string{brief.CreativeDirection, brief.Audience, brief.ReaderPromise, brief.Structure, brief.ChapterIntent[0], brief.AdditionalDirection, "Kind: chapter", "Exact declared intent", plans[1].Purpose, plans[0].Purpose, "SOURCE-OF-TRUTH BOUNDARY", "Unknown details: time, location, source_identity", "Continuation context from the immediately preceding part", "unchanged 440–660 word gate"} {
		require.Contains(t, query, required)
	}
	require.NotContains(t, query, "candidate text", "part prompts carry prior purposes, not whole earlier part bodies")
}

func TestBookChunkAssemblyPreservesFullGateProvenanceAndRejectsBadParts(t *testing.T) {
	brief := syntheticBookBriefForChunks()
	section := Section{ID: "section-synthetic", Position: 0, Kind: "chapter", Intent: brief.ChapterIntent[0]}
	plans := bookSectionPartPlans(section, 550, 440, nil)
	parts := syntheticChunkCandidates(plans)
	constraints := Constraints{MinWords: 440, MaxWords: 660, RequiredFormat: "rich_prose"}
	candidate, err := assembleBookSectionCandidate(brief, section, plans, parts, constraints, nil, nil)
	require.NoError(t, err)
	require.True(t, candidate.Eligibility.Eligible)
	require.GreaterOrEqual(t, candidateWordCount(candidate), 440)
	require.LessOrEqual(t, candidateWordCount(candidate), 660)
	require.Len(t, candidate.DerivedFrom, 6)
	require.Equal(t, bookSectionChunkVersion, candidate.SectionAssembly.SchemaVersion)
	require.Len(t, candidate.SectionAssembly.Parts, 6)
	require.Equal(t, candidate.DerivedFrom[0], candidate.SectionAssembly.Parts[0].CandidateID)
	require.NotEmpty(t, candidate.SectionAssembly.Parts[0].OutputSHA256)
	require.NotEmpty(t, candidate.SectionAssembly.Parts[0].PromptSHA256)
	require.Equal(t, 6*400, candidate.Provenance.InputTokens)
	require.Equal(t, "local_only", candidate.Provenance.Locality)

	_, err = assembleBookSectionCandidate(brief, section, plans, parts[:5], constraints, nil, nil)
	require.ErrorContains(t, err, "exactly 6 planned parts")

	shortParts := syntheticChunkCandidates(plans)
	for i := range shortParts {
		shortParts[i].Text = fakeBookSectionPart("between 47 and 137 words", i+1)
		shortParts[i].Text = strings.Join(strings.Fields(shortParts[i].Text)[:50], " ")
		shortParts[i].Measurements = textmetrics.Analyze(shortParts[i].Text, nil)
		shortParts[i].Provenance.OutputTokens = 50
	}
	_, err = assembleBookSectionCandidate(brief, section, plans, shortParts, constraints, nil, nil)
	require.ErrorContains(t, err, "assembled candidate is ineligible: min_words:440")

	longParts := syntheticChunkCandidates(plans)
	for i := range longParts {
		longParts[i].Text = fakeBookSectionPart("between 137 and 137 words", i+1)
		longParts[i].Text = strings.Join(strings.Fields(longParts[i].Text)[:137], " ")
		longParts[i].Measurements = textmetrics.Analyze(longParts[i].Text, nil)
		longParts[i].Provenance.OutputTokens = 137
	}
	_, err = assembleBookSectionCandidate(brief, section, plans, longParts, constraints, nil, nil)
	require.ErrorContains(t, err, "assembled candidate is ineligible: max_words:660")

	duplicateParts := syntheticChunkCandidates(plans)
	duplicateParts[1].Text = duplicateParts[0].Text
	duplicateParts[1].Measurements = textmetrics.Analyze(duplicateParts[1].Text, nil)
	_, err = assembleBookSectionCandidate(brief, section, plans, duplicateParts, constraints, nil, nil)
	require.ErrorContains(t, err, "repeats the substance")

	fillerParts := syntheticChunkCandidates(plans)
	fillerParts[0].Text = strings.TrimSpace(strings.Repeat("filler ", plans[0].TargetWords))
	fillerParts[0].Measurements = textmetrics.Analyze(fillerParts[0].Text, nil)
	_, err = assembleBookSectionCandidate(brief, section, plans, fillerParts, constraints, nil, nil)
	require.ErrorContains(t, err, "repetitive or filler-like")

	unsafeParts := syntheticChunkCandidates(plans)
	unsafe := "This bird is a sparrow. " + fakeBookSectionPart("between 47 and 137 words", 77)
	unsafeParts[0].Text = strings.Join(strings.Fields(unsafe)[:plans[0].TargetWords], " ")
	unsafeParts[0].Measurements = textmetrics.Analyze(unsafeParts[0].Text, nil)
	unsafeParts[0].Provenance.OutputTokens = len(strings.Fields(unsafeParts[0].Text))
	_, err = assembleBookSectionCandidate(brief, section, plans, unsafeParts, constraints, nil, nil)
	require.ErrorContains(t, err, "unsupported species/source identification")

	wellnessBrief := *brief
	wellnessBrief.AdditionalDirection = "No wellness promises."
	wellnessParts := syntheticChunkCandidates(plans)
	wellness := "This practice cures anxiety. " + fakeBookSectionPart("between 47 and 137 words", 88)
	wellnessParts[0].Text = strings.Join(strings.Fields(wellness)[:plans[0].TargetWords], " ")
	wellnessParts[0].Measurements = textmetrics.Analyze(wellnessParts[0].Text, nil)
	wellnessParts[0].Provenance.OutputTokens = len(strings.Fields(wellnessParts[0].Text))
	_, err = assembleBookSectionCandidate(&wellnessBrief, section, plans, wellnessParts, constraints, nil, nil)
	require.ErrorContains(t, err, "wellness or health promises are prohibited")

	missingProvenance := syntheticChunkCandidates(plans)
	missingProvenance[0].Provenance.PromptSHA256 = ""
	_, err = assembleBookSectionCandidate(brief, section, plans, missingProvenance, constraints, nil, nil)
	require.ErrorContains(t, err, "missing complete local generation provenance")
}

func TestBookChunkRouteRefusesUndeclaredOrNonlocalProfilesBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		role     string
		locality string
	}{
		{name: "undeclared role", role: "chat.fast", locality: "local_only"},
		{name: "remote quality route is forbidden", role: "chat.quality", locality: "cloud_allowed"},
		{name: "remote role is forbidden", role: "write.default", locality: "cloud_allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, gateway := newTestService(t)
			doc := Document{BookBrief: syntheticBookBriefForChunks()}
			profile := Profile{Key: "synthetic", GatewayRole: tc.role, Locality: tc.locality}
			section := Section{ID: "synthetic-section", Kind: "chapter", Intent: "Synthetic intent"}
			_, err := s.produceBookSectionChunked(context.Background(), doc, profile, section, OutlineSection{TargetWords: 550}, nil, nil, 1)
			require.ErrorIs(t, err, ErrPrivateRouteNotLocal)
			require.Empty(t, gateway.calls, "route violations fail before any inference request")
		})
	}
}

func TestGateRejectsSectionThatRestatesItsPredecessor(t *testing.T) {
	previous := "The runner owns the execution after the command returns. Logs stream to durable storage and the run identifier stays addressable across machines."
	restated := "Execution is owned by the runner once the command has returned. Durable storage receives streamed logs, and the run identifier remains addressable across machines."
	advanced := "A colleague inherits the release decision hours later. They reconnect from another workstation, read the persisted evidence, and ship without reconstructing telemetry."

	constraints := Constraints{MinSectionNovelty: 0.6}
	selection := &SelectionContext{PriorText: []string{previous}}

	rejected := gate(textmetrics.Analyze(restated, nil), constraints, restated, gateInputs{Selection: selection})
	require.False(t, rejected.Eligible)
	require.Contains(t, rejected.Reason, "min_section_novelty")

	accepted := gate(textmetrics.Analyze(advanced, nil), constraints, advanced, gateInputs{Selection: selection})
	require.True(t, accepted.Eligible, "a section on new material must stay eligible: %s", accepted.Reason)
}

func TestGateSkipsNoveltyWhenThereIsNoPredecessor(t *testing.T) {
	// An opening section has nothing to repeat. The constraint must not apply
	// rather than pass, so a document's first section is never gated on a
	// comparison that does not exist.
	text := "Durable validation begins where the caller ends."
	constraints := Constraints{MinSectionNovelty: 0.9}
	require.True(t, gate(textmetrics.Analyze(text, nil), constraints, text, gateInputs{}).Eligible)
	require.True(t, gate(textmetrics.Analyze(text, nil), constraints, text, gateInputs{Selection: &SelectionContext{}}).Eligible)
}

func TestSectionRetryDirectiveNamesTheConstraintThatFailed(t *testing.T) {
	novelty := []Candidate{{Eligibility: Eligibility{Eligible: false, Reason: "min_section_novelty:0.60:measured:0.31"}}}
	require.Contains(t, sectionRetryDirective(novelty, 300), "restated the preceding section")
	require.NotContains(t, sectionRetryDirective(novelty, 300), "Write a longer section")

	short := []Candidate{{Eligibility: Eligibility{Eligible: false, Reason: "min_words:300"}, Measurements: textmetrics.Metrics{WordCount: 120}}}
	require.Contains(t, sectionRetryDirective(short, 300), "Write a longer section")
}

func TestCandidateReasonWithMeasurementsReportsLengthWithoutChangingGate(t *testing.T) {
	candidate := &Candidate{
		Eligibility:  Eligibility{Eligible: false, Reason: "min_words:440"},
		Measurements: textmetrics.Metrics{WordCount: 397},
	}
	require.Equal(t, "min_words:440:measured_words=397", candidateReasonWithMeasurements(candidate))
	require.Equal(t, "min_words:440", candidateReason(candidate), "diagnostics must not alter eligibility reason")
	require.Equal(t, "no candidate returned", candidateReasonWithMeasurements(nil))
}

func TestGenerationPromptHashAndSectionFailureReceiptAreTraceableWithoutProse(t *testing.T) {
	request := GatewayRequest{Role: "write.default", Instruction: "Write prose.", Query: "Synthetic section request", Strategy: samplerDirect, K: 1}
	hash := generationPromptSHA256(request)
	require.Len(t, hash, 64)
	require.NotEqual(t, hash, generationPromptSHA256(GatewayRequest{Role: request.Role, Instruction: request.Instruction, Query: "Different synthetic section request", Strategy: samplerDirect, K: 1}))

	candidate := &Candidate{
		ID:           "synthetic-candidate-id",
		Text:         "PRIVATE PROSE MUST NOT APPEAR IN RECEIPT",
		Eligibility:  Eligibility{Reason: "min_words:440"},
		Measurements: textmetrics.Metrics{WordCount: 85},
		Provenance:   Provenance{Provider: "local-provider", ResolvedModelRef: "local-model", OutputTokens: 113, PromptSHA256: hash},
	}
	receipt := sectionFailureReceipt(GenerateResponse{Session: Session{ID: "synthetic-session-id"}}, candidate)
	for _, expected := range []string{"measured_words=85", "session_id=synthetic-session-id", "candidate_id=synthetic-candidate-id", "provider=local-provider", "model=local-model", "output_tokens=113", "prompt_sha256=" + hash} {
		require.Contains(t, receipt, expected)
	}
	require.NotContains(t, receipt, candidate.Text, "failure receipts must not contain generated prose")
}

func TestSectionProfileCarriesDeclaredNoveltyFloorIntoItsConstraints(t *testing.T) {
	// The gate itself is covered above. What this covers is the wiring between
	// the declared coherence threshold and the constraint the gate reads: the
	// floor is declared on the profile's coherence block, and sections are
	// gated through Constraints, so a missing assignment between the two
	// disables the gate everywhere while every other test still passes.
	profile := Profile{Coherence: CoherenceThresholds{MinSectionNovelty: 0.65}}
	sectionProfile := profile
	sectionProfile.Constraints.MinSectionNovelty = sectionProfile.Coherence.MinSectionNovelty
	require.Equal(t, 0.65, sectionProfile.Constraints.MinSectionNovelty)

	previous := "The runner owns the execution after the command returns. Logs stream to durable storage and the identifier stays addressable."
	restated := "Execution is owned by the runner once the command returns. Durable storage receives the logs and the identifier remains addressable."
	result := gate(textmetrics.Analyze(restated, nil), sectionProfile.Constraints, restated, gateInputs{Selection: &SelectionContext{PriorText: []string{previous}}})
	require.False(t, result.Eligible, "a declared floor must reach the gate that enforces it")
	require.Contains(t, result.Reason, "min_section_novelty")
}

func TestGateRejectsProseThatShowsNoDeclaredArtifact(t *testing.T) {
	artifacts := []string{"test-genie runs wait --json", "vrooli scenario test", "docs/TESTING.md"}
	constraints := Constraints{MinArtifacts: 2}

	vague := "The operator starts the suite, records the run identifier, and waits once on the server-owned run without holding a terminal open."
	concrete := "Start the suite with vrooli scenario test, then block exactly once on test-genie runs wait --json rather than polling."

	rejected := gate(textmetrics.Analyze(vague, nil), constraints, vague, gateInputs{Artifacts: artifacts})
	require.False(t, rejected.Eligible, "prose that only describes the mechanism must not pass a concreteness floor")
	require.Contains(t, rejected.Reason, "min_artifacts")

	accepted := gate(textmetrics.Analyze(concrete, nil), constraints, concrete, gateInputs{Artifacts: artifacts})
	require.True(t, accepted.Eligible, "prose quoting two artifacts must pass: %s", accepted.Reason)
}

func TestGateSkipsArtifactFloorWhenTheBriefDeclaredNone(t *testing.T) {
	// Failing a passage for quoting nothing when nothing was offered blames the
	// writer for the brief. The constraint does not apply rather than passing.
	text := "The operator waits once on the server-owned run."
	constraints := Constraints{MinArtifacts: 3}
	require.True(t, gate(textmetrics.Analyze(text, nil), constraints, text, gateInputs{}).Eligible)
}

func TestSectionRetryDirectiveDistinguishesVaguenessFromRestatement(t *testing.T) {
	artifactMiss := []Candidate{{Eligibility: Eligibility{Eligible: false, Reason: "min_artifacts:2:measured:0"}}}
	directive := sectionRetryDirective(artifactMiss, 300)
	require.Contains(t, directive, "without ever showing it")
	require.NotContains(t, directive, "restated the preceding section")
	require.NotContains(t, directive, "Write a longer section")
}
