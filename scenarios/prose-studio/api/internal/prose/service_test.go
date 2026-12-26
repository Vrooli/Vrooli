package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	_ "modernc.org/sqlite"
)

type fakeGateway struct {
	calls          []GatewayRequest
	omitCPUReceipt bool
}

type privateErrorGateway struct{ cause error }

func (g privateErrorGateway) Generate(context.Context, GatewayRequest) ([]GatewayCandidate, error) {
	return nil, g.cause
}

type claimPhraseGateway struct {
	responses map[string]string
	calls     []GatewayRequest
}

func (g *claimPhraseGateway) Generate(_ context.Context, request GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, request)
	return []GatewayCandidate{{Text: g.responses[request.Query], Provider: "synthetic", Model: "fixture"}}, nil
}

func (f *fakeGateway) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	callIndex := len(f.calls)
	f.calls = append(f.calls, req)
	if strings.HasPrefix(req.Query, "Create a concise ordered outline") {
		return []GatewayCandidate{{Text: `[{"intent":"opening","summary":"Establish the central problem and promise.","target_words":120},{"intent":"evidence","summary":"Show the evidence and explain its significance.","target_words":180},{"intent":"conclusion","summary":"Close with the practical implication for the reader.","target_words":100}]`, Provider: "fake", Model: "fake-model", TemperatureSupport: "supported", CostMicros: 100}}, nil
	}
	out := make([]GatewayCandidate, req.K)
	for i := range out {
		seed := []string{"A crisp opening about trust.", "A vivid opening about craft.", "A practical opening about proof.", "A reflective opening about change.", "A measured opening about care."}[(callIndex+i)%5]
		text := padToRequestedBand(req.Query, seed)
		if strings.Contains(req.Query, "Structured section part") {
			text = fakeBookSectionPart(req.Query, callIndex+i)
		}
		out[i] = GatewayCandidate{Text: text, Provider: "fake", Model: "fake-model", InputTokens: estimateContextTokens(req.Query), OutputTokens: len(strings.Fields(text)), TemperatureSupport: "supported", CostMicros: 100, HintOrdinal: i + 1}
		if req.CPUOnly && !f.omitCPUReceipt {
			out[i].Provider, out[i].CostMicros = "ollama", 0
			out[i].CPUWorker = CPUWorkerReceipt{Model: out[i].Model, ArtifactDigestSHA256: strings.Repeat("a", 64), ObservedAt: "2026-11-30T10:00:00Z"}
		}
	}
	return out, nil
}

func fakeBookSectionPart(query string, seed int) string {
	match := bandPattern.FindStringSubmatch(query)
	if match == nil {
		return "fixture did not receive a part word band"
	}
	low, _ := strconv.Atoi(match[1])
	high, _ := strconv.Atoi(match[2])
	target := (low + high) / 2
	words := make([]string, 0, target)
	words = append(words, "synthetic", "fixture", "part", fmt.Sprintf("number%d", seed))
	for len(words) < target {
		words = append(words, "distinctivefixtureword"+fixtureAlpha(len(words)+seed*target))
	}
	return strings.Join(words[:target], " ") + "."
}

func fixtureAlpha(n int) string {
	var out []byte
	for n >= 0 {
		out = append([]byte{byte('a' + n%26)}, out...)
		n = n/26 - 1
		if n < 0 {
			break
		}
	}
	return string(out)
}

var bandPattern = regexp.MustCompile(`between (\d+) and (\d+) words`)

// padToRequestedBand makes the fixture answer the length contract the section
// prompt states. The previous fixture returned a five-word sentence for every
// section and every test passed, because the section gate carried no word floor
// at all — the fixture was only honest by accident of a missing constraint.
func padToRequestedBand(query, seed string) string {
	match := bandPattern.FindStringSubmatch(query)
	if match == nil {
		return seed
	}
	low, _ := strconv.Atoi(match[1])
	high, _ := strconv.Atoi(match[2])
	target := (low + high) / 2
	words := strings.Fields(seed)
	for len(words) < target {
		words = append(words, "filler")
	}
	return strings.Join(words[:target], " ") + "."
}

func TestRarestPolicySelectsNonFirstCandidate(t *testing.T) {
	set := textmetrics.SetMetrics{PairwiseSimilarity: [][]float64{{0, .9, .2}, {.9, 0, .1}, {.2, .1, 0}}}
	candidates := []Candidate{{ID: "first", SetIndex: 0, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}}, {ID: "middle", SetIndex: 1, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}}, {ID: "rare", SetIndex: 2, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}}}
	selected := choose(candidates, "threshold_then_rarest", map[string]float64{"threshold": .5}, 1, nil)
	require.NotNil(t, selected)
	require.Equal(t, "rare", selected.ID, "rarest policy must read the candidate's own similarity row")
}

func TestRarestPolicyHonoursThreshold(t *testing.T) {
	set := textmetrics.SetMetrics{PairwiseSimilarity: [][]float64{{0, .9, .2}, {.9, 0, .1}, {.2, .1, 0}}}
	candidates := []Candidate{{ID: "first", SetIndex: 0, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}}, {ID: "middle", SetIndex: 1, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}}, {ID: "rare", SetIndex: 2, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}}}
	selected := choose(candidates, "threshold_then_rarest", map[string]float64{"threshold": .95}, 1, nil)
	require.NotNil(t, selected)
	require.Equal(t, "first", selected.ID, "when no candidate clears the threshold, policy must fall back to the eligible set")
}

func TestUniformPolicyVariesWithSeed(t *testing.T) {
	candidates := []Candidate{{ID: "a", Eligibility: Eligibility{Eligible: true}}, {ID: "b", Eligibility: Eligibility{Eligible: true}}, {ID: "c", Eligibility: Eligibility{Eligible: true}}}
	first := choose(candidates, "sample_uniform", nil, 1, nil)
	second := choose(candidates, "sample_uniform", nil, 2, nil)
	require.NotEqual(t, first.ID, second.ID, "uniform policy must use the persisted seed rather than a fixed middle element")
}

func TestInstructionCarriesExemplars(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "exemplar-voice", Exemplars: []string{"Short, concrete sentences.", "Show the evidence before the claim."}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "exemplar-profile", StyleRefs: []string{"exemplar-voice"}})
	require.NoError(t, err)
	resolved, err := s.ResolveProfile(ctx, "exemplar-profile")
	require.NoError(t, err)
	require.Contains(t, resolved.InstructionText, "Short, concrete sentences.")
	require.Contains(t, resolved.InstructionText, "Show the evidence before the claim.")
}

func TestInstructionCarriesLexiconAndTargets(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "lexicon-voice", Lexicon: []string{"proof", "builder"}, Targets: map[string]float64{"mattr": .7}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "lexicon-profile", StyleRefs: []string{"lexicon-voice"}})
	require.NoError(t, err)
	resolved, err := s.ResolveProfile(ctx, "lexicon-profile")
	require.NoError(t, err)
	require.Contains(t, resolved.InstructionText, "proof")
	require.Contains(t, resolved.InstructionText, "builder")
	require.Contains(t, resolved.InstructionText, "Target mattr")
}

func TestCoherenceVariesWithInput(t *testing.T) {
	repetitive := textmetrics.CrossSectionRepetition([]string{"proof builds trust", "proof builds trust"})
	different := textmetrics.CrossSectionRepetition([]string{"proof builds trust", "orchards change slowly"})
	require.NotEqual(t, repetitive, different)
}

func TestFeasibilityRefusesOversizedProfile(t *testing.T) {
	s, _ := newTestService(t)
	_, err := s.CreateProfile(context.Background(), Profile{Key: "oversized", Budget: Budget{MaxOutputTokens: 100}, ContextPolicy: ContextPolicy{FullTextTokenBudget: 80, SummarizeBeyond: 80, DeclaredContextCeiling: 200}})
	require.ErrorIs(t, err, ErrContextInfeasible)
}

func TestGateEnforcesReadingGrade(t *testing.T) {
	measurement := textmetrics.Analyze("A very long sentence with many words that should produce a measurable reading grade for this constraint.", nil)
	result := gate(measurement, Constraints{MaxGrade: 1}, "A very long sentence with many words that should produce a measurable reading grade for this constraint.", gateInputs{})
	require.False(t, result.Eligible)
	require.Contains(t, result.Reason, "max_grade")
}

func TestGateEnforcesRequiredFormat(t *testing.T) {
	measurement := textmetrics.Analyze("plain prose", nil)
	result := gate(measurement, Constraints{RequiredFormat: "bullet_list"}, "plain prose", gateInputs{})
	require.False(t, result.Eligible)
	require.Contains(t, result.Reason, "required_format")
}

func TestConformanceReportsEveryDeclaredTarget(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "targeted", Targets: map[string]float64{"mattr": .1, "type_token_ratio": .1, "flesch_kincaid": 0}})
	require.NoError(t, err)
	report, err := s.Conformance(ctx, "targeted", "Proof builds trust.")
	require.NoError(t, err)
	verdicts := report["verdicts"].(map[string]map[string]any)
	require.Len(t, verdicts, 3)
}

func TestOutputCapScalesWithCandidateCount(t *testing.T) {
	base := Profile{Budget: Budget{MaxOutputTokens: 100}, Sampler: Sampler{Kind: samplerDirect, K: 1}}
	set := base
	set.Sampler = Sampler{Kind: samplerVSStandard, K: 10}
	require.Greater(t, effectiveOutputCap(set), effectiveOutputCap(base))
}

type shortGateway struct{}

func (shortGateway) Generate(context.Context, GatewayRequest) ([]GatewayCandidate, error) {
	return []GatewayCandidate{{Text: "one candidate", Provider: "fake", Model: "fake", MaxOutputTokensEffective: 100, MaxOutputTokensSource: "request"}}, nil
}

func TestShortSetDegradesWithNamedReason(t *testing.T) {
	db, err := sql.Open("sqlite", "file:prose-short-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	s := NewWithGateway(db, shortGateway{})
	ctx := context.Background()
	_, err = s.CreateProfile(ctx, Profile{Key: "short", Sampler: Sampler{Kind: samplerVSStandard, K: 3}, Budget: Budget{MaxOutputTokens: 100}})
	require.NoError(t, err)
	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "short", Query: "q", IncludeCandidates: true})
	require.NoError(t, err)
	require.NotNil(t, out.Degraded)
	require.Equal(t, "short_candidate_set", out.Degraded.Kind)
}

func TestSectionCommitWritesCommittedCandidate(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "section", Sampler: Sampler{Kind: samplerDirect, K: 1}})
	require.NoError(t, err)
	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "section", Query: "opening", IncludeCandidates: true})
	require.NoError(t, err)
	section := Section{ID: "section-1", DocumentID: "doc-1", ProfileKey: "section", SessionID: out.Session.ID}
	require.NoError(t, s.commitSectionCandidate(ctx, section.ID, out.Candidates[0].ID, section))
	var stored Section
	require.NoError(t, s.loadJSON(ctx, "prose_sections", section.ID, &stored))
	require.Equal(t, out.Candidates[0].ID, stored.CommittedCandidateID)
}

func TestContextSnapshotNamesItsInputs(t *testing.T) {
	s, _ := newTestService(t)
	snapshot := s.buildContextSnapshot(context.Background(), Document{OutlineID: "outline-1"}, []Section{{ID: "section-1"}}, []string{"proof", "conclusion"})
	require.Equal(t, "outline-1", snapshot.OutlineRef)
	require.Equal(t, []string{"section-1"}, snapshot.PriorSectionRefs)
	require.Equal(t, []string{"proof", "conclusion"}, snapshot.FollowingIntents)
}

func TestAssembleSectionContextCarriesLongFormInputsWithoutIdentifiers(t *testing.T) {
	s, _ := newTestService(t)
	contextText, err := s.assembleSectionContext(context.Background(), Document{Title: "A durable title"}, "Opening\nEvidence\nClose", Section{Position: 1, Intent: "Evidence", Summary: "Show the measured result", TargetWords: 180}, 3, nil)
	require.NoError(t, err)
	require.Contains(t, contextText, "A durable title")
	require.Contains(t, contextText, "Opening\nEvidence\nClose")
	require.Contains(t, contextText, "Current section: 2 of 3")
	require.Contains(t, contextText, "Length target: approximately 180 words")
	require.NotRegexp(t, recordIdentifierPattern, contextText)
}

func TestBookSectionPromptBoundsRepeatedContextAndRetainsBriefIntent(t *testing.T) {
	s, gateway := newTestService(t)
	ctx := context.Background()
	profile, err := s.CreateProfile(ctx, Profile{
		Key: "book-context-test", GatewayRole: "write.default", Locality: "local_only",
		Sampler:       Sampler{Kind: samplerDirect, K: 1, MaxOutputTokens: 2048},
		Budget:        Budget{MaxOutputTokens: 2048},
		ContextPolicy: ContextPolicy{FullTextTokenBudget: 1024, SummarizeBeyond: 1024, AlwaysFullPrevious: false},
	})
	require.NoError(t, err)
	brief := &BookBrief{
		SchemaVersion: "book-brief/v1", Title: "The Synthetic Atlas",
		CreativeDirection:   "Copper lines on warm paper; restrained and precise.",
		Audience:            "Adult beginners walking familiar streets.",
		ReaderPromise:       "Teach careful listening without claiming species identification.",
		Structure:           "Organize by listening practice, not chronology.",
		ChapterIntent:       []string{"Threshold: settle into listening.", "Layers: distinguish near and far sounds."},
		FrontMatterIntent:   []string{"A note about observation and uncertainty."},
		BackMatterIntent:    []string{"A glossary of invented notation."},
		AdditionalDirection: "No wellness promises or unsupported identification claims.",
		ProductionMetadata:  &BookProductionMetadata{Subtitle: "Synthetic subtitle", Language: "en", TrimWidthIn: 6, TrimHeightIn: 9, MarginIn: 0.5, ContentOrigin: "synthetic", GeneratedWithAI: true},
	}
	doc := Document{ID: "book-context-doc", Title: brief.Title, ProfileKey: profile.Key, BookBrief: brief, OutlineText: "OUTLINE-DUPLICATION-MARKER\n" + strings.Repeat("duplicate slot ", 80)}
	prior := make([]Section, 3)
	fullBodies := make([]string, len(prior))
	for i := range prior {
		id := fmt.Sprintf("prior-section-%d", i)
		candidateID := fmt.Sprintf("prior-candidate-%d", i)
		fullBodies[i] = fmt.Sprintf("prior-only-body-marker-%d ", i) + strings.Repeat("established listening detail ", 90)
		candidate := Candidate{ID: candidateID, Text: fullBodies[i]}
		require.NoError(t, s.saveJSON(ctx, "prose_candidates", candidateID, candidate))
		prior[i] = Section{ID: id, Position: i, Intent: fmt.Sprintf("Prior intent %d", i), CommittedCandidateID: candidateID}
	}
	snapshot, err := s.prepareContextSnapshot(ctx, doc, prior, ContextSnapshot{})
	require.NoError(t, err)
	require.Len(t, snapshot.FullTextSectionRefs, 1, "only the newest predecessor should remain full under the 1,024-token budget")
	require.Len(t, snapshot.SummarizedSectionRefs, 2)
	var summaryCalls []GatewayRequest
	for _, call := range gateway.calls {
		summaryCalls = append(summaryCalls, call)
	}
	require.Len(t, summaryCalls, 2)
	for _, call := range summaryCalls {
		require.Equal(t, "summarize.faithful", call.Role)
		require.Equal(t, "local_only", call.Locality, "private prior text cannot fall back to a hosted route")
		require.Equal(t, prosePrivacyClass, call.PrivacyClass)
		require.Equal(t, prosePrivacySource, call.PrivacySource)
	}

	planned := OutlineSection{Kind: "chapter", Intent: brief.ChapterIntent[0], Summary: "Teach the opening practice.", TargetWords: 550}
	section := Section{Position: 3, Kind: planned.Kind, Intent: planned.Intent, Summary: planned.Summary, TargetWords: planned.TargetWords, Context: snapshot}
	contextText, err := s.assembleSectionContext(ctx, doc, doc.OutlineText, section, 7, prior)
	require.NoError(t, err)
	query := sectionRequestQuery(doc, planned, contextText, 440, 660, 550)
	for _, retained := range []string{
		brief.CreativeDirection, brief.Audience, brief.ReaderPromise, brief.Structure,
		brief.ChapterIntent[0], brief.ChapterIntent[1], brief.FrontMatterIntent[0],
		brief.BackMatterIntent[0], brief.AdditionalDirection,
		"Section kind: chapter", "Section intent: " + brief.ChapterIntent[0],
		"HARD SECTION LENGTH: write between 440 and 660 words",
	} {
		require.Contains(t, query, retained)
	}
	require.NotContains(t, query, "OUTLINE-DUPLICATION-MARKER", "deterministic book slots already live in the full brief")
	require.NotContains(t, query, fullBodies[0], "summarized predecessor text must replace full prior prose")
	require.NotContains(t, query, fullBodies[1])
	require.Less(t, len(query), 3*(len(fullBodies[0])+len(fullBodies[1])+len(fullBodies[2]))/4,
		"book prompt should be materially smaller than duplicating all complete predecessors")
	require.Equal(t, 1, strings.Count(query, "The Synthetic Atlas"), "the book title should appear only in the serialized brief")
}

func TestStructuredSingleCandidatePreservesDeclaredJSON(t *testing.T) {
	texts, _, err := decodeCandidates(GatewayRequest{K: 1, SchemaJSON: outlineSchema}, `[{"intent":"opening","summary":"hook","target_words":100}]`)
	require.NoError(t, err)
	require.Equal(t, `[{"intent":"opening","summary":"hook","target_words":100}]`, texts[0])
}

func TestCreateDocumentOwnsOutlineAndSectionSessions(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "long-form", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)

	doc, err := s.CreateDocument(ctx, Document{Title: "A measured document", ProfileKey: "long-form"}, nil)
	require.NoError(t, err)
	require.Equal(t, "assembled", doc.Status)
	require.Len(t, doc.SectionIDs, 3)
	require.NotEmpty(t, doc.OutlineID)
	for _, section := range doc.Sections {
		require.NotEmpty(t, section.SessionID)
		require.NotEmpty(t, section.CommittedCandidateID)
		require.Equal(t, doc.OutlineID, section.Context.OutlineRef)
	}
}

func newTestService(t *testing.T) (*Service, *fakeGateway) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:prose-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	fake := &fakeGateway{}
	return NewWithGateway(db, fake), fake
}

func TestProfilePrivacyClassReachesGatewayAndProvenance(t *testing.T) {
	s, gateway := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{
		Key:          "reader-facing",
		Locality:     "remote_only",
		PrivacyClass: "INTERNAL",
		Sampler:      Sampler{Kind: samplerDirect, K: 1},
		Budget:       Budget{MaxOutputTokens: 128},
	})
	require.NoError(t, err)

	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "reader-facing", Query: "write a short note", IncludeCandidates: true})
	require.NoError(t, err)
	require.NotEmpty(t, gateway.calls)
	require.Equal(t, "INTERNAL", gateway.calls[0].PrivacyClass)
	require.Equal(t, "INTERNAL", out.Candidates[0].Provenance.PrivacyClass)

	_, err = s.CreateProfile(ctx, Profile{
		Key:          "unknown-sensitivity",
		PrivacyClass: "RESTRICTED",
		Sampler:      Sampler{Kind: samplerDirect, K: 1},
	})
	require.ErrorIs(t, err, ErrUnknownPrivacyClass)
}

func TestPrivateEphemeralGenerationDoesNotPersistRequestOrOutput(t *testing.T) {
	db, err := sql.Open("sqlite", "file:prose-private-ephemeral-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	gateway := &fakeGateway{}
	s := NewWithGateway(db, gateway)
	ctx := context.Background()
	_, err = s.CreateProfile(ctx, Profile{Key: "private-local", Locality: "local_only", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}})
	require.NoError(t, err)

	const marker = "SYNTHETIC_PRIVATE_QUERY_MARKER"
	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "private-local", Query: marker, IncludeCandidates: true, PersistenceMode: "private_ephemeral"})
	require.NoError(t, err)
	require.Equal(t, "ephemeral", out.Session.Status)
	require.Empty(t, out.Session.Query)
	require.NotEmpty(t, out.Session.ID, "the response should expose only an opaque session reference")
	require.Len(t, out.Candidates, 1)
	require.Len(t, gateway.calls, 1)
	require.Equal(t, marker, gateway.calls[0].Query, "the synthetic request must reach the in-memory gateway")

	for _, table := range []string{"prose_sessions", "prose_rounds", "prose_candidates", "prose_selection_events"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count))
		require.Zero(t, count, "%s must remain empty for an ephemeral generation", table)
	}
}

func TestPrivateEphemeralRequiresLocalOnlyAndNoSavedArtifacts(t *testing.T) {
	db, err := sql.Open("sqlite", "file:prose-private-preflight-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	gateway := &fakeGateway{}
	s := NewWithGateway(db, gateway)
	ctx := context.Background()
	_, err = s.CreateProfile(ctx, Profile{Key: "not-local", Locality: "local_first", Sampler: Sampler{Kind: samplerDirect, K: 1}})
	require.NoError(t, err)
	_, err = s.Generate(ctx, GenerateRequest{ProfileKey: "not-local", Query: "synthetic", PersistenceMode: "private_ephemeral"})
	require.ErrorIs(t, err, ErrPrivateRouteNotLocal)
	require.Empty(t, gateway.calls)

	_, err = s.CreateProfile(ctx, Profile{Key: "private-local", Locality: "local_only", Sampler: Sampler{Kind: samplerDirect, K: 1}})
	require.NoError(t, err)
	_, err = s.Generate(ctx, GenerateRequest{ProfileKey: "private-local", Query: "synthetic", SessionID: "existing-session", PersistenceMode: "private_ephemeral"})
	require.ErrorIs(t, err, ErrPrivateSessionResume)
	require.Empty(t, gateway.calls)

	_, err = s.CreateProfile(ctx, Profile{Key: "requires-artifacts", Locality: "local_only", Sampler: Sampler{Kind: samplerDirect, K: 1}, Constraints: Constraints{RequireArtifacts: true}})
	require.NoError(t, err)
	_, err = s.Generate(ctx, GenerateRequest{ProfileKey: "requires-artifacts", Query: "synthetic", PersistenceMode: "private_ephemeral"})
	require.ErrorIs(t, err, ErrArtifactsRequired)
	require.Empty(t, gateway.calls, "refusal must happen before inference")

	for _, table := range []string{"prose_sessions", "prose_rounds", "prose_candidates", "prose_selection_events"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count))
		require.Zero(t, count, "%s must remain empty after preflight refusal", table)
	}
}

func TestPrivateEphemeralSanitizesGatewayErrors(t *testing.T) {
	db, err := sql.Open("sqlite", "file:prose-private-error-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	s := NewWithGateway(db, privateErrorGateway{cause: errors.New("provider failure echoed SYNTHETIC_PRIVATE_ERROR_MARKER")})
	_, err = s.CreateProfile(context.Background(), Profile{Key: "private-local", Locality: "local_only", Sampler: Sampler{Kind: samplerDirect, K: 1}})
	require.NoError(t, err)

	_, err = s.Generate(context.Background(), GenerateRequest{ProfileKey: "private-local", Query: "SYNTHETIC_PRIVATE_ERROR_MARKER", PersistenceMode: "private_ephemeral"})
	require.ErrorIs(t, err, ErrPrivateInferenceFailed)
	require.NotContains(t, err.Error(), "SYNTHETIC_PRIVATE_ERROR_MARKER")
	var count int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM prose_sessions").Scan(&count))
	require.Zero(t, count)
}

func TestPrivateInferenceFailureCodeUsesTypedEvidence(t *testing.T) {
	secret := "SYNTHETIC_PRIVATE_ERROR_MARKER"
	inference := &gatewayInferenceError{
		code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, message: secret,
	}
	require.Equal(t, "INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE", privateInferenceFailureCode(inference))
	require.Equal(t, "deadline_exceeded", privateInferenceFailureCode(fmt.Errorf("%s: %w", secret, context.DeadlineExceeded)))
	require.Equal(t, "unknown", privateInferenceFailureCode(errors.New(secret)))
}

func TestExactSupportedClaimPhrasesRefuseSyntheticInflation(t *testing.T) {
	db, err := sql.Open("sqlite", "file:prose-exact-claims-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))

	claim := "I contributed to 3 shipped features."
	gateway := &claimPhraseGateway{responses: map[string]string{
		"supported":       claim,
		"inflated verb":   "I led 3 shipped features.",
		"inflated result": claim + " That drove 80% more revenue.",
	}}
	s := NewWithGateway(db, gateway)
	ctx := context.Background()
	_, err = s.CreateProfile(ctx, Profile{
		Key: "claim-only-local", Locality: "local_only",
		Sampler:     Sampler{Kind: samplerDirect, K: 1},
		Constraints: Constraints{RequireExactClaimPhrases: true},
	})
	require.NoError(t, err)
	request := func(query string, claims []string) GenerateRequest {
		return GenerateRequest{ProfileKey: "claim-only-local", Query: query, IncludeCandidates: true,
			PersistenceMode: "private_ephemeral", SupportedClaimPhrases: claims}
	}

	supported, err := s.Generate(ctx, request("supported", []string{claim}))
	require.NoError(t, err)
	require.Len(t, supported.Candidates, 1)
	require.True(t, supported.Candidates[0].Eligibility.Eligible)
	require.Contains(t, gateway.calls[0].Instruction, claim)

	verbInflation, err := s.Generate(ctx, request("inflated verb", []string{claim}))
	require.NoError(t, err)
	require.False(t, verbInflation.Candidates[0].Eligibility.Eligible)
	require.Equal(t, "unsupported_claim_phrase:sentence_1", verbInflation.Candidates[0].Eligibility.Reason)

	resultInflation, err := s.Generate(ctx, request("inflated result", []string{claim}))
	require.NoError(t, err)
	require.False(t, resultInflation.Candidates[0].Eligibility.Eligible)
	require.Equal(t, "unsupported_claim_phrase:sentence_2", resultInflation.Candidates[0].Eligibility.Reason)

	_, err = s.Generate(ctx, request("supported", nil))
	require.ErrorIs(t, err, ErrSupportedClaimsRequired)
	require.Len(t, gateway.calls, 3, "a missing truth base must refuse before gateway dispatch")
	for _, table := range []string{"prose_sessions", "prose_rounds", "prose_candidates", "prose_selection_events"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count))
		require.Zero(t, count, "%s must remain empty for private truth-base checks", table)
	}
}

func TestExactClaimPhraseGateRejectsAnExtraUnsupportedSentence(t *testing.T) {
	base := []string{"I contributed to 3 shipped features."}
	plain := gate(textmetrics.Metrics{WordCount: 6}, Constraints{RequireExactClaimPhrases: true}, base[0], gateInputs{SupportedClaimPhrases: base})
	require.True(t, plain.Eligible)

	strengthened := gate(textmetrics.Metrics{WordCount: 6}, Constraints{RequireExactClaimPhrases: true}, "I led 3 shipped features.", gateInputs{SupportedClaimPhrases: base})
	require.False(t, strengthened.Eligible)
	require.Equal(t, "unsupported_claim_phrase:sentence_1", strengthened.Reason)

	added := gate(textmetrics.Metrics{WordCount: 11}, Constraints{RequireExactClaimPhrases: true}, base[0]+" That drove 80% more revenue.", gateInputs{SupportedClaimPhrases: base})
	require.False(t, added.Eligible)
	require.Equal(t, "unsupported_claim_phrase:sentence_2", added.Reason)

	require.ErrorIs(t, validateSupportedClaimPhrases([]string{""}), ErrInvalidSupportedClaims)
	require.ErrorIs(t, validateSupportedClaimPhrases([]string{"First claim. Second claim."}), ErrInvalidSupportedClaims)
}

func TestStyleResolutionDetectsCyclesAndConflicts(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "base", Directives: []string{"plain"}, Targets: map[string]float64{"mattr": 0.5}})
	require.NoError(t, err)
	_, err = s.CreateStyle(ctx, Style{Key: "voice", Parent: "base", Targets: map[string]float64{"mattr": 0.5}})
	require.NoError(t, err)
	_, err = s.CreateStyle(ctx, Style{Key: "base", Parent: "voice"})
	require.Error(t, err)
	_, err = s.CreateStyle(ctx, Style{Key: "conflict", Parent: "base", Targets: map[string]float64{"mattr": 0.9}})
	require.NoError(t, err)
	_, err = s.ResolveProfile(ctx, "missing")
	if err == nil {
		t.Fatal("missing profile unexpectedly resolved")
	}
	_, err = s.resolveStyle(ctx, "conflict", map[string]bool{})
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrStyleResolutionConflict), err)
}

func TestGenerateMeasuresSetContainsUncalibratedHintsAndAttributesCost(t *testing.T) {
	s, gateway := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "voice", Directives: []string{"use concrete verbs"}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "blog", StyleRefs: []string{"voice"}, Sampler: Sampler{Kind: "vs_standard", K: 3, Tau: .7, TemperatureStance: "ignored"}, SelectionPolicy: "threshold_then_rarest", GatewayRole: "write.diverse", Budget: Budget{MaxOutputTokens: 512}})
	require.NoError(t, err)
	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "blog", Query: "why governed writing matters", IncludeCandidates: true})
	require.NoError(t, err)
	require.Len(t, out.Candidates, 3)
	require.Equal(t, 1, len(gateway.calls))
	require.Equal(t, "write.diverse", gateway.calls[0].Role)
	var cost int64
	for _, c := range out.Candidates {
		require.NotNil(t, c.VerbalizedHint)
		require.False(t, c.VerbalizedHint.Calibrated)
		require.NotNil(t, c.Measurements)
		require.True(t, c.Provenance.MachineGenerated)
		cost += c.Provenance.CostMicros
	}
	require.Equal(t, out.Round.TotalCostMicros, cost)
	resolved, err := s.ResolveProfile(ctx, "blog")
	require.NoError(t, err)
	require.Contains(t, resolved.InstructionText, "use concrete verbs")
	if out.Selected != nil {
		_, err = s.SessionAction(ctx, "commit", out.Session.ID, out.Selected.ID)
		require.NoError(t, err)
		_, err = s.CreateStyle(ctx, Style{Key: "voice", Directives: []string{"new version"}})
		require.Error(t, err, "committed style reference must be immutable")
	}
}

func TestSemanticProfileRecordsLexicalFallbackWhenGatewayCannotEmbed(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	require.NoError(t, func() error {
		_, err := s.CreateProfile(ctx, Profile{Key: "semantic", MeasurementTiers: []string{"deterministic_and_semantic"}, Sampler: Sampler{Kind: samplerVSStandard, K: 2}, Budget: Budget{MaxOutputTokens: 100}})
		return err
	}())
	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "semantic", Query: "subject", IncludeCandidates: true})
	require.NoError(t, err)
	require.Contains(t, out.Round.MeasurementBasis, "lexical")
	require.Contains(t, out.Round.MeasurementFallback, "embedding_unavailable")
	require.NotEmpty(t, out.Round.LexicalSetMeasurements)
}

type recordingSemanticGateway struct {
	*fakeGateway
	embedRequests []EmbeddingRequest
}

func (g *recordingSemanticGateway) Embed(_ context.Context, request EmbeddingRequest) (EmbeddingResponse, error) {
	g.embedRequests = append(g.embedRequests, request)
	first, second := make([]float64, minimumEmbeddingDimension), make([]float64, minimumEmbeddingDimension)
	first[0], second[1] = 1, 1
	return EmbeddingResponse{
		Dimension: minimumEmbeddingDimension,
		Vectors:   [][]float64{first, second},
		Provider:  "fixture-local", Model: "fixture-embedding",
	}, nil
}

func TestSemanticProfileUsesSourcedConfidentialLocalEmbeddingContract(t *testing.T) {
	s, _ := newTestService(t)
	semanticGateway := &recordingSemanticGateway{fakeGateway: &fakeGateway{}}
	s.gateway = semanticGateway
	ctx := context.Background()
	require.NoError(t, func() error {
		_, err := s.CreateProfile(ctx, Profile{Key: "semantic", MeasurementTiers: []string{"deterministic_and_semantic"}, Sampler: Sampler{Kind: samplerVSStandard, K: 2}, Budget: Budget{MaxOutputTokens: 100}})
		return err
	}())
	_, err := s.Generate(ctx, GenerateRequest{ProfileKey: "semantic", Query: "private editorial subject"})
	require.NoError(t, err)
	require.Len(t, semanticGateway.embedRequests, 1)
	request := semanticGateway.embedRequests[0]
	require.Equal(t, "embedding.default", request.Role)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, request.Profile)
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, request.PrivacyClass)
	require.Equal(t, prosePrivacySource, request.PrivacyProvenance)
}

func TestSemanticDocumentMeasurementUsesSourcedConfidentialLocalEmbeddingContract(t *testing.T) {
	semanticGateway := &recordingSemanticGateway{fakeGateway: &fakeGateway{}}
	s := &Service{gateway: semanticGateway}
	_, _, err := s.semanticSectionRepetition(context.Background(), []string{"private section one", "private section two"})
	require.NoError(t, err)
	require.Len(t, semanticGateway.embedRequests, 1)
	request := semanticGateway.embedRequests[0]
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, request.Profile)
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, request.PrivacyClass)
	require.Equal(t, prosePrivacySource, request.PrivacyProvenance)
}

func TestConformanceSeparatesAntiPatternAndPreferredSpansAndHonoursComparator(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "marketing", AntiPatterns: []string{"hype drift"}, Lexicon: []string{"evidence"}, Targets: map[string]float64{"flesch_kincaid_grade_max": 20}, TargetDirections: map[string]string{"flesch_kincaid_grade_max": "at_most"}})
	require.NoError(t, err)
	report, err := s.Conformance(ctx, "marketing", "Evidence supports this grounded claim. Avoid hype drift.")
	require.NoError(t, err)
	require.NotEmpty(t, report["anti_pattern_spans"])
	require.NotEmpty(t, report["preferred_lexicon_spans"])
	verdicts := report["verdicts"].(map[string]map[string]any)
	require.Equal(t, "at_most", verdicts["flesch_kincaid_grade_max"]["direction"])
}

func TestTransformsRecordSourceAndAxisCellsArePlanned(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "transform", Locality: "local_only", GatewayRole: "chat.quality", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 100}})
	require.NoError(t, err)
	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "transform", Query: "subject", IncludeCandidates: true})
	require.NoError(t, err)
	derived, err := s.TransformCandidate(ctx, out.Candidates[0].ID, "reading_level", map[string]any{"target_grade": 8})
	require.NoError(t, err)
	require.Equal(t, []string{out.Candidates[0].ID}, derived.DerivedFrom)
	require.Equal(t, out.Candidates[0].ID, derived.Transform.SourceCandidate)
	require.Equal(t, "local_only", out.Candidates[0].Provenance.Locality)
	require.Equal(t, "local_only", derived.Provenance.Locality)

	// Candidates written before locality was included in provenance must not
	// gain the gateway's broader default route when transformed.
	out.Candidates[0].Provenance.Locality = ""
	require.NoError(t, s.saveJSON(ctx, "prose_candidates", out.Candidates[0].ID, out.Candidates[0]))
	_, err = s.TransformCandidate(ctx, out.Candidates[0].ID, "simplification", map[string]any{"target_words": 20})
	require.NoError(t, err)
	gateway := s.gateway.(*fakeGateway)
	require.Len(t, gateway.calls, 3)
	require.Equal(t, "local_only", gateway.calls[0].Locality)
	require.Equal(t, "local_only", gateway.calls[1].Locality)
	require.Equal(t, "local_only", gateway.calls[2].Locality)
	require.Equal(t, "chat.quality", out.Candidates[0].Provenance.GatewayRole)
	require.Equal(t, "write.default", derived.Provenance.GatewayRole)
	require.Equal(t, generationPromptSHA256(gateway.calls[1]), derived.Provenance.PromptSHA256)
	require.NotEqual(t, out.Candidates[0].Provenance.PromptSHA256, derived.Provenance.PromptSHA256)
	space := AxisSpace{Key: "marketing", Axes: []Axis{{Name: "audience", Variants: []string{"builder", "operator"}}, {Name: "framing", Variants: []string{"evidence", "lesson"}}}}
	cells := PlanAxisCells(space)
	require.Len(t, cells, 4)
	require.Len(t, ComputeCellCoverage(space, []Candidate{{AxisCell: cells[0].Key}}).Missed, 3)
}

func TestCompositeGenerationCoversEveryAxisCell(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "composite", Sampler: Sampler{Kind: samplerComposite, K: 1}, Budget: Budget{MaxOutputTokens: 100}})
	require.NoError(t, err)
	space := AxisSpace{Key: "marketing", Axes: []Axis{{Name: "audience", Variants: []string{"builder", "operator"}}, {Name: "framing", Variants: []string{"evidence", "lesson"}}}}
	result, err := s.GenerateComposite(ctx, GenerateRequest{ProfileKey: "composite", Query: "subject"}, space)
	require.NoError(t, err)
	require.Len(t, result.Candidates, 4)
	require.Len(t, result.Coverage.Planned, 4)
	require.Len(t, result.Coverage.Covered, 4)
	require.Empty(t, result.Coverage.Missed)
	for _, candidate := range result.Candidates {
		require.NotEmpty(t, candidate.AxisCell)
	}
}

func TestDeclarationsAreFileAuthorityAndDeletedFilesBecomeUnregistered(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	root := t.TempDir()
	dir := filepath.Join(root, ".vrooli", "prose-studio")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	content := []byte(`{"schema_version":"1","kind":"profile","key":"content/blog","created_by":"content-desk","record":{"sampler":{"kind":"direct","k":1},"gateway_role":"write.default","budget":{"max_output_tokens":256}}}`)
	first := filepath.Join(dir, "blog.json")
	second := filepath.Join(dir, "collision.json")
	require.NoError(t, os.WriteFile(first, content, 0o644))
	require.NoError(t, os.WriteFile(second, content, 0o644))
	declarations, err := s.Reindex(ctx, root)
	require.NoError(t, err)
	require.Len(t, declarations, 2)
	require.Contains(t, []string{declarations[0].Status, declarations[1].Status}, "collision")
	_, err = s.CreateProfile(ctx, Profile{Key: "content/blog"})
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrProfileDeclared), err)
	require.NoError(t, os.Remove(first))
	declarations, err = s.Reindex(ctx, root)
	require.NoError(t, err)
	foundUnregistered := false
	for _, d := range declarations {
		if d.Path == first && d.Status == "unregistered" {
			foundUnregistered = true
		}
	}
	require.True(t, foundUnregistered)
}

func TestRegistryIsIntrospectable(t *testing.T) {
	s, _ := newTestService(t)
	registry := s.Registry()
	require.NotEmpty(t, registry.Samplers)
	require.NotEmpty(t, registry.Policies)
	for _, policy := range registry.Policies {
		require.NotNil(t, policy.ParameterSchema)
	}
}

func TestRerollPreservesSessionAndSendsNegativeContext(t *testing.T) {
	s, gateway := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "voice", Directives: []string{"use concrete verbs"}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "reroll", StyleRefs: []string{"voice"}, Sampler: Sampler{Kind: "direct", K: 3}, Budget: Budget{MaxOutputTokens: 128}})
	require.NoError(t, err)
	first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "reroll", Query: "write an opening", IncludeCandidates: true})
	require.NoError(t, err)
	_, err = s.SessionAction(ctx, "pin", first.Session.ID, first.Candidates[0].ID)
	require.NoError(t, err)
	second, err := s.Reroll(ctx, first.Session.ID, true)
	require.NoError(t, err)
	require.Len(t, second.Candidates, 2)
	require.Equal(t, []string{first.Candidates[0].Text}, second.Round.NegativeContext.Pinned)
	require.Equal(t, second.Round.NegativeContext.Pinned, gateway.calls[1].Negative.Pinned)
}

func TestBoundedLocalChapterRetainsIneligibleCandidateAndProvenance(t *testing.T) {
	s, gateway := newTestService(t)
	ctx := context.Background()
	const key = "prose-studio/book-chapter-local-quality"
	root, err := filepath.Abs("../../../")
	require.NoError(t, err)
	_, err = s.Reindex(ctx, root)
	require.NoError(t, err)

	out, err := s.Generate(ctx, GenerateRequest{
		ProfileKey: key, Query: "Draft a short workbook chapter.",
		CPUOnly: true, IncludeCandidates: true, PersistenceMode: "private_ephemeral",
	})
	require.NoError(t, err)
	require.Nil(t, out.Selected)
	require.Empty(t, out.SelectedCandidates)
	require.Len(t, out.Candidates, 1)
	candidate := out.Candidates[0]
	require.False(t, candidate.Eligibility.Eligible)
	require.Equal(t, "min_words:440", candidate.Eligibility.Reason)
	require.Len(t, gateway.calls, 1)
	require.Contains(t, gateway.calls[0].Instruction, "at least 440 words")
	require.Contains(t, gateway.calls[0].Instruction, "at most 660 words")
	require.Equal(t, "chat.quality", candidate.Provenance.GatewayRole)
	require.Equal(t, "local_only", candidate.Provenance.Locality)
	require.Equal(t, generationPromptSHA256(gateway.calls[0]), candidate.Provenance.PromptSHA256)
	require.NotEmpty(t, candidate.Provenance.CPUWorker.ArtifactDigestSHA256)
}

func TestCPUOnlySessionPreservesRoutingAcrossCandidateWork(t *testing.T) {
	s, gateway := newTestService(t)
	ctx := context.Background()
	profile := Profile{Key: "cpu", Locality: "local_only", Sampler: Sampler{Kind: samplerDirect, K: 1}}
	_, err := s.CreateProfile(ctx, profile)
	require.NoError(t, err)
	first, err := s.Generate(ctx, GenerateRequest{ProfileKey: profile.Key, Query: "opening", CPUOnly: true, IncludeCandidates: true})
	require.NoError(t, err)
	_, err = s.Reroll(ctx, first.Session.ID, true)
	require.NoError(t, err)
	_, err = s.Generate(ctx, GenerateRequest{ProfileKey: profile.Key, Query: "revision", SessionID: first.Session.ID})
	require.NoError(t, err)
	derived, err := s.TransformCandidate(ctx, first.Candidates[0].ID, "simplification", nil)
	require.NoError(t, err)
	require.NotEmpty(t, derived.Provenance.CPUWorker.ArtifactDigestSHA256)
	gateway.omitCPUReceipt = true
	_, err = s.TransformCandidate(ctx, derived.ID, "elaboration", nil)
	require.ErrorContains(t, err, "verified CPU worker receipt")
	require.Len(t, gateway.calls, 5)
	for _, call := range gateway.calls {
		require.True(t, call.CPUOnly)
		require.Equal(t, "local_only", call.Locality)
	}
}

func TestLongFormAssemblyUsesOrderedCommittedSectionsAndCoherence(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	require.NoError(t, func() error {
		_, err := s.CreateStyle(ctx, Style{Key: "blog-voice", Directives: []string{"use concrete verbs"}})
		return err
	}())
	require.NoError(t, func() error {
		_, err := s.CreateProfile(ctx, Profile{Key: "blog-profile", StyleRefs: []string{"blog-voice"}, Sampler: Sampler{Kind: "direct", K: 1}, Budget: Budget{MaxOutputTokens: 256}})
		return err
	}())
	doc, err := s.CreateDocument(ctx, Document{Title: "Governed writing", ProfileKey: "blog-profile", StyleKey: "blog-voice", OutlineID: "outline-1"}, []Section{
		{Position: 0, Intent: "opening", Context: ContextSnapshot{OutlineRef: "outline-1", EstimatedTokens: 80}},
		{Position: 1, Intent: "proof", Context: ContextSnapshot{OutlineRef: "outline-1", PriorSectionRefs: []string{"section-0"}, EstimatedTokens: 120}},
	})
	require.NoError(t, err)
	require.Len(t, doc.SectionIDs, 2)
	first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "blog-profile", Query: "opening", IncludeCandidates: true})
	require.NoError(t, err)
	second, err := s.Generate(ctx, GenerateRequest{ProfileKey: "blog-profile", Query: "proof", IncludeCandidates: true})
	require.NoError(t, err)
	var firstSection, secondSection Section
	require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[0], &firstSection))
	require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[1], &secondSection))
	firstSection.CommittedCandidateID = first.Candidates[0].ID
	secondSection.CommittedCandidateID = second.Candidates[0].ID
	require.NoError(t, s.saveSection(ctx, firstSection))
	require.NoError(t, s.saveSection(ctx, secondSection))
	assembled, err := s.AssembleDocument(ctx, doc.ID)
	require.NoError(t, err)
	require.Equal(t, "assembled", assembled.Status)
	require.Contains(t, assembled.AssembledText, first.Candidates[0].Text)
	require.Contains(t, assembled.AssembledText, second.Candidates[0].Text)
	require.Less(t, strings.Index(assembled.AssembledText, first.Candidates[0].Text), strings.Index(assembled.AssembledText, second.Candidates[0].Text))
	require.Contains(t, assembled.Coherence.(map[string]any)["basis"], "textmetrics.CrossSectionRepetition")
}

func TestVerbalizedDecodeRanksByProbabilityAndKeepsEmissionOrder(t *testing.T) {
	req := GatewayRequest{Strategy: samplerVSStandard, K: 3}
	value := `[{"text":"tail reading","probability":0.05},{"text":"modal reading","probability":0.60},{"text":"middle reading","probability":0.20}]`

	texts, ordinals, err := decodeCandidates(req, value)
	require.NoError(t, err)

	// Emission order is preserved: reordering the set by the model's own
	// probability would make a quality proxy the presentation order.
	require.Equal(t, []string{"tail reading", "modal reading", "middle reading"}, texts)
	// Rank 1 is the highest verbalized probability, wherever it was emitted.
	require.Equal(t, []int{3, 1, 2}, ordinals)
}

func TestVerbalizedDecodeRejectsMalformedSets(t *testing.T) {
	req := GatewayRequest{Strategy: samplerVSStandard, K: 2}

	_, _, err := decodeCandidates(req, `[{"text":"  ","probability":0.1}]`)
	require.ErrorIs(t, err, ErrMalformedCandidateSet)

	_, _, err = decodeCandidates(req, `[{"text":"fine","probability":1.4}]`)
	require.ErrorIs(t, err, ErrMalformedCandidateSet)

	_, _, err = decodeCandidates(req, `[]`)
	require.Error(t, err)
}

func TestDirectDecodeClaimsNoOrderingSignal(t *testing.T) {
	// A strategy that elicits no probability must report ordinal zero rather
	// than a positional index dressed up as the model's ordering.
	texts, ordinals, err := decodeCandidates(GatewayRequest{Strategy: samplerDirect, K: 2}, `["one","two"]`)
	require.NoError(t, err)
	require.Equal(t, []string{"one", "two"}, texts)
	require.Equal(t, []int{0, 0}, ordinals)
}

func TestVerbalizedSchemaAndInstructionCarryCountAndThreshold(t *testing.T) {
	require.Equal(t, vsCandidateSchema, gatewaySchema(GatewayRequest{Strategy: samplerVSStandard, K: 5}))
	require.Contains(t, vsCandidateSchema, `"probability"`)

	instruction := verbalizedInstruction(5, 0.10)
	// The count and threshold cannot ride in the schema subset, so they must be
	// in words or the strategy is a label rather than a technique.
	require.Contains(t, instruction, "Return 5 substantially different responses")
	require.Contains(t, instruction, "below 0.10")
	require.Contains(t, instruction, "Do not make a candidate strange for the sake of novelty")
}

func TestProfileRefusesUnexercisableVerbalizedConfiguration(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "vs-voice", Directives: []string{"plain"}})
	require.NoError(t, err)

	_, err = s.CreateProfile(ctx, Profile{Key: "vs-single", StyleRefs: []string{"vs-voice"}, Sampler: Sampler{Kind: samplerVSStandard, K: 1}})
	require.ErrorContains(t, err, "requires k >= 2")

	_, err = s.CreateProfile(ctx, Profile{Key: "vs-tau", StyleRefs: []string{"vs-voice"}, Sampler: Sampler{Kind: samplerVSStandard, K: 3, Tau: 1.5}})
	require.ErrorContains(t, err, "tau must fall in [0,1]")

	_, err = s.CreateProfile(ctx, Profile{Key: "vs-locality", StyleRefs: []string{"vs-voice"}, Sampler: Sampler{Kind: samplerVSStandard, K: 3, Tau: 0.1}, Locality: "nowhere"})
	require.ErrorIs(t, err, ErrUnknownLocality)
}

// declaredProfile writes one valid declaration into root's declaration dir.
func declaredProfile(t *testing.T, root, file, key string) string {
	t.Helper()
	dir := filepath.Join(root, ".vrooli", "prose-studio")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	body := `{"schema_version":"1","kind":"profile","key":"` + key + `","created_by":"content-desk","record":{"sampler":{"kind":"direct","k":1},"gateway_role":"write.default","budget":{"max_output_tokens":256}}}`
	path := filepath.Join(dir, file)
	require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
	return path
}

func TestReindexNeverUnregistersAnotherConsumersDeclarations(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	rootA, rootB := t.TempDir(), t.TempDir()
	pathA := declaredProfile(t, rootA, "a.json", "consumer-a/blog")
	pathB := declaredProfile(t, rootB, "b.json", "consumer-b/blog")

	_, err := s.Reindex(ctx, rootA)
	require.NoError(t, err)
	_, err = s.Reindex(ctx, rootB)
	require.NoError(t, err)

	// Rescanning A must not claim B's declaration disappeared: a scan is
	// authoritative only over the subtree it walked.
	declarations, err := s.Reindex(ctx, rootA)
	require.NoError(t, err)
	for _, d := range declarations {
		if d.Path == pathB {
			t.Fatalf("scan of %s unregistered another consumer's declaration %s", rootA, pathB)
		}
	}
	require.FileExists(t, pathA)

	// B is still resolvable, which is the property the bug actually destroyed.
	_, err = s.latestProfile(ctx, "consumer-b/blog")
	require.NoError(t, err)
}

func TestReindexWithoutRootRefusesRatherThanUnregisteringEverything(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	root := t.TempDir()
	declaredProfile(t, root, "a.json", "consumer-a/blog")
	_, err := s.Reindex(ctx, root)
	require.NoError(t, err)

	// No root given and no default configured: this must fail loudly instead of
	// scanning nothing and calling every registered declaration missing.
	_, err = s.Reindex(ctx, "")
	require.ErrorIs(t, err, ErrDeclarationRootMissing)
	_, err = s.latestProfile(ctx, "consumer-a/blog")
	require.NoError(t, err, "a refused reindex must leave records intact")

	// A configured default makes the rootless call mean "my own declarations".
	s.SetDeclarationsRoot(root)
	_, err = s.Reindex(ctx, "")
	require.NoError(t, err)
	_, err = s.latestProfile(ctx, "consumer-a/blog")
	require.NoError(t, err)
}

func TestReindexRefusesAnUnresolvableRoot(t *testing.T) {
	s, _ := newTestService(t)
	_, err := s.Reindex(context.Background(), filepath.Join(t.TempDir(), "absent"))
	require.ErrorIs(t, err, ErrDeclarationRootMissing)
}

func TestContextWindowNeverReachesTheCaller(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "cw-voice", Directives: []string{"plain"}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "cw", StyleRefs: []string{"cw-voice"}, Sampler: Sampler{Kind: samplerDirect, K: 1}})
	require.NoError(t, err)

	resolved, err := s.ResolveProfile(ctx, "cw")
	require.NoError(t, err)
	// The resolved profile intentionally carries no provider context-window fact.
	resolvedJSON, err := json.Marshal(resolved)
	require.NoError(t, err)
	require.NotContains(t, string(resolvedJSON), "context_window")

	out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cw", Query: "write something", IncludeCandidates: true})
	require.NoError(t, err)
	provenanceJSON, err := json.Marshal(out.Candidates[0].Provenance)
	require.NoError(t, err)
	require.NotContains(t, string(provenanceJSON), "context_window")

	// A profile whose ceiling would exceed any plausible window must still be
	// accepted while the window is unknown: an undeclared ceiling refuses nothing.
	_, err = s.CreateProfile(ctx, Profile{Key: "cw-huge", StyleRefs: []string{"cw-voice"}, Sampler: Sampler{Kind: samplerDirect, K: 1}, ContextPolicy: ContextPolicy{FullTextTokenBudget: 900000, SummarizeBeyond: 900000}})
	require.NoError(t, err)
}

func TestComparabilityRefusesRoundsGeneratedUnderDifferentConditions(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "cmp-voice", Directives: []string{"plain"}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "cmp-direct", StyleRefs: []string{"cmp-voice"}, Sampler: Sampler{Kind: samplerDirect, K: 3}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "cmp-vs", StyleRefs: []string{"cmp-voice"}, Sampler: Sampler{Kind: samplerVSStandard, K: 3, Tau: 0.1}})
	require.NoError(t, err)

	directA, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cmp-direct", Query: "q"})
	require.NoError(t, err)
	directB, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cmp-direct", Query: "q"})
	require.NoError(t, err)
	vs, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cmp-vs", Query: "q"})
	require.NoError(t, err)

	// Same conditions compare.
	require.NoError(t, s.CompareRounds(ctx, directA.Round.ID, directB.Round.ID))
	// Strategy is the variable under test, so two sets drawn under otherwise
	// identical conditions must compare — that comparison is the measurement
	// the scenario exists to make.
	require.NoError(t, s.CompareRounds(ctx, directA.Round.ID, vs.Round.ID))

	// The threshold is excluded from the key as a strategy-owned parameter, but
	// it stays on the round: dropping it from comparability must not drop it
	// from the record.
	require.InDelta(t, 0.1, vs.Round.Strategy.Tau, 1e-9)
	require.Equal(t, samplerVSStandard, vs.Round.Strategy.Kind)
}

func TestComparabilityStillRefusesGenuinelyDifferentConditions(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateStyle(ctx, Style{Key: "cond-voice", Directives: []string{"plain"}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "cond-k3", StyleRefs: []string{"cond-voice"}, Sampler: Sampler{Kind: samplerVSStandard, K: 3, Tau: 0.1}})
	require.NoError(t, err)
	_, err = s.CreateProfile(ctx, Profile{Key: "cond-k5", StyleRefs: []string{"cond-voice"}, Sampler: Sampler{Kind: samplerVSStandard, K: 5, Tau: 0.1}})
	require.NoError(t, err)

	k3, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cond-k3", Query: "q"})
	require.NoError(t, err)
	k5, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cond-k5", Query: "q"})
	require.NoError(t, err)

	// Candidate count changes the pairwise structure a set-diversity number
	// summarises, so it stays a condition even though strategy no longer is.
	require.Error(t, s.CompareRounds(ctx, k3.Round.ID, k5.Round.ID))
}
