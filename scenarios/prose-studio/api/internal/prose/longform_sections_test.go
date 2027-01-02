package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
	_ "modernc.org/sqlite"
)

func TestDeclaredDocumentShape(t *testing.T) {
	t.Run("section count follows policy and document override [REQ:PS-P0-031]", func(t *testing.T) {
		s, gateway := newOutlineService(t)
		ctx := context.Background()
		profile := Profile{
			Key: "shape-031", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128},
			Constraints: Constraints{MaxWords: 1000},
			Composition: CompositionPolicy{TargetSectionWords: 200, MinSections: 4, MaxSections: 7},
		}
		_, err := s.CreateProfile(ctx, profile)
		require.NoError(t, err)
		derived, err := s.CreateDocument(ctx, Document{Title: "Derived shape", ProfileKey: "shape-031"}, nil)
		require.NoError(t, err)
		require.Len(t, derived.Outline, 5)
		require.Contains(t, gateway.callLog[0].Query, "array of 5 sections")

		overridden, err := s.CreateDocument(ctx, Document{Title: "Overridden shape", ProfileKey: "shape-031", SectionCount: 6}, nil)
		require.NoError(t, err)
		require.Len(t, overridden.Outline, 6)
		require.Contains(t, gateway.callLog[1].Query, "array of 6 sections")
	})

	t.Run("outline decoder and schema fix no section count [REQ:PS-P0-031]", func(t *testing.T) {
		five := makeOutlineJSON(5)
		outline, err := decodeOutline(five, 4, 7)
		require.NoError(t, err)
		require.Len(t, outline, 5)
		_, err = decodeOutline(five, 1, 3)
		require.ErrorIs(t, err, ErrMalformedOutline)
		require.NotContains(t, outlineSchema, "section_1")
		require.NotContains(t, outlineSchema, "minItems")
		require.NotContains(t, outlineSchema, "maxItems")
	})

	t.Run("evaluation harness reads a declared band not a constant [REQ:PS-P0-031]", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "evals", "blog.primary.json"))
		require.NoError(t, err)
		var spec struct {
			SectionCountRange []int `json:"section_count_range"`
		}
		require.NoError(t, json.Unmarshal(raw, &spec))
		require.Len(t, spec.SectionCountRange, 2)
		require.Less(t, spec.SectionCountRange[0], spec.SectionCountRange[1], "the eval declares a range rather than one fixed count")
		script, err := os.ReadFile(filepath.Join("..", "..", "..", "evals", "run-blog.sh"))
		require.NoError(t, err)
		require.Contains(t, string(script), "section_count_range")
	})
}

func TestSectionLengthAndFormat(t *testing.T) {
	t.Run("section gate enforces both floor and ceiling from target [REQ:PS-P0-032]", func(t *testing.T) {
		profile := Profile{Composition: CompositionPolicy{SectionWordTolerance: 0.25}}
		minWords, maxWords := sectionWordBand(profile, 400)
		require.Equal(t, 300, minWords)
		require.Equal(t, 500, maxWords)
		adjusted, _ := profileForSection(profile, 400)
		require.Equal(t, 300, adjusted.Constraints.MinWords)
		require.Equal(t, 500, adjusted.Constraints.MaxWords)
		require.False(t, gateForText("short passage only.", adjusted.Constraints).Eligible, "material undershoot must be ineligible")
		long := strings.Repeat("The durable runner keeps evidence after the caller disconnects. ", 60)
		result := gateForText(long, adjusted.Constraints)
		require.False(t, result.Eligible)
		require.Contains(t, result.Reason, "max_words:500")
		ok := strings.Repeat("The durable runner keeps evidence after the caller disconnects. ", 40)
		require.True(t, gateForText(ok, adjusted.Constraints).Eligible)
	})

	t.Run("section format honours the profile rich prose declaration [REQ:PS-P0-032]", func(t *testing.T) {
		rich := "Use the command to start a run:\n- run the suite\n- wait once\n```sh\nvrooli scenario test prose-studio\n```"
		profile := Profile{Composition: CompositionPolicy{SectionFormat: "rich_prose"}}
		require.Equal(t, "rich_prose", sectionRequiredFormat(profile))
		adjusted, _ := profileForSection(profile, 400)
		require.Equal(t, "rich_prose", adjusted.Constraints.RequiredFormat)
		metrics := textmetrics.Analyze(rich, nil)
		require.False(t, matchesRequiredFormat("paragraph", metrics, rich))
		require.True(t, matchesRequiredFormat(adjusted.Constraints.RequiredFormat, metrics, rich))
		require.True(t, gateForText(rich, Constraints{RequiredFormat: adjusted.Constraints.RequiredFormat}).Eligible)
	})
}

func TestPredecessorContextAndBudget(t *testing.T) {
	t.Run("committed predecessors reach prompt and snapshot with continuity [REQ:PS-P0-033]", func(t *testing.T) {
		s, gateway := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "predecessor-033", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Predecessors", ProfileKey: "predecessor-033"}, nil)
		require.NoError(t, err)

		var first, last Section
		require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[0], &first))
		require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[2], &last))
		require.Equal(t, doc.SectionIDs[:2], last.Context.PriorSectionRefs)
		require.Equal(t, doc.SectionIDs[:2], last.Context.FullTextSectionRefs)
		var firstCandidate Candidate
		require.NoError(t, s.loadJSON(ctx, "prose_candidates", first.CommittedCandidateID, &firstCandidate))
		prompts := sectionPrompts(gateway)
		require.Contains(t, prompts[2], firstCandidate.Text)
		require.Contains(t, prompts[2], "Continuity requirement:")
		require.Contains(t, prompts[2], "Do not restate")
		require.NotContains(t, prompts[0], "Prior section")
	})

	t.Run("prior context budget is independent of output cap [REQ:PS-P0-033]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		small, err := s.CreateProfile(ctx, Profile{Key: "budget-033-small", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 64}})
		require.NoError(t, err)
		large, err := s.CreateProfile(ctx, Profile{Key: "budget-033-large", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 16384}})
		require.NoError(t, err)
		require.Equal(t, defaultFullTextTokenBudget, small.ContextPolicy.FullTextTokenBudget)
		require.Equal(t, defaultFullTextTokenBudget, large.ContextPolicy.FullTextTokenBudget)
		require.NotEqual(t, small.ContextPolicy.FullTextTokenBudget, small.Budget.MaxOutputTokens)
		require.Equal(t, 120, sectionContextBudget(Profile{ContextPolicy: ContextPolicy{FullTextTokenBudget: 500, SummarizeBeyond: 120}}))
	})
}

func TestContinuationSelection(t *testing.T) {
	t.Run("least redundancy then closeness to target selects continuation [REQ:PS-P0-034]", func(t *testing.T) {
		prior := "Server owned runs survive the caller because test genie takes ownership when the command returns."
		repeat := Candidate{ID: "repeat", Text: prior, Measurements: textmetrics.Metrics{WordCount: 16}, Eligibility: Eligibility{Eligible: true}}
		distinct := Candidate{ID: "distinct", Text: "Operators reconnect later and inspect the recorded identifier without repeating hours of work.", Measurements: textmetrics.Metrics{WordCount: 14}, Eligibility: Eligibility{Eligible: true}}
		selected := choose([]Candidate{repeat, distinct}, policyContinuation, nil, 1, &SelectionContext{PriorText: []string{prior}, TargetWords: 14})
		require.NotNil(t, selected)
		require.Equal(t, "distinct", selected.ID)

		short := Candidate{ID: "short", Text: "Too brief.", Measurements: textmetrics.Metrics{WordCount: 2}, Eligibility: Eligibility{Eligible: true}}
		right := Candidate{ID: "right", Text: "About the right size for the outline cell.", Measurements: textmetrics.Metrics{WordCount: 8}, Eligibility: Eligibility{Eligible: true}}
		selected = choose([]Candidate{short, right}, policyContinuation, nil, 1, &SelectionContext{TargetWords: 8})
		require.NotNil(t, selected)
		require.Equal(t, "right", selected.ID)
	})

	t.Run("selection ignores sibling distance and hints deterministically [REQ:PS-P0-034]", func(t *testing.T) {
		text := "The durable runner keeps evidence after disconnect."
		twin := Candidate{ID: "twin", Text: text, Measurements: textmetrics.Metrics{WordCount: 7}, Eligibility: Eligibility{Eligible: true}}
		outlier := Candidate{ID: "outlier", Text: "Orchards bloom slowly beneath cold spring rain.", VerbalizedHint: &VerbalizedHint{Ordinal: 9}, Measurements: textmetrics.Metrics{WordCount: 7}, Eligibility: Eligibility{Eligible: true}}
		selection := &SelectionContext{TargetWords: 7}
		first := choose([]Candidate{twin, outlier}, policyContinuation, nil, 1, selection)
		second := choose([]Candidate{twin, outlier}, policyContinuation, nil, 1, selection)
		require.NotNil(t, first)
		require.Equal(t, "twin", first.ID, "identical redundancy and length resolve by input order, not sibling outlier distance or hint rank")
		require.Equal(t, first.ID, second.ID, "the same measurement must produce the same deterministic choice")
	})
}

func TestCoherenceRepairWork(t *testing.T) {
	t.Run("repair rewrites the most redundant section in place under negative conditioning [REQ:PS-P0-035]", func(t *testing.T) {
		s, gateway := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "repair-035", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Repairable document", ProfileKey: "repair-035"}, nil)
		require.NoError(t, err)
		originalIDs := append([]string(nil), doc.SectionIDs...)
		originalCommitted := map[string]string{}
		for _, section := range doc.Sections {
			originalCommitted[section.ID] = section.CommittedCandidateID
		}

		_, err = s.CreateProfile(ctx, Profile{
			Key: "repair-035", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128},
			Composition: CompositionPolicy{SectionCount: 3, MaxRepairRounds: 1},
			Coherence:   CoherenceThresholds{MaxCrossSectionRepetition: 0.01},
		})
		require.NoError(t, err)
		repaired, err := s.ResumeDocument(ctx, doc.ID)
		require.NoError(t, err)
		require.Equal(t, originalIDs, repaired.SectionIDs, "repair rewrites a section in place rather than appending one")
		require.Len(t, sectionPrompts(gateway), 4, "three original sections plus one bounded repair")
		repairCalls := 0
		for _, call := range gateway.calls {
			if isSectionCall(call) && len(call.Negative.Rejected) > 0 {
				repairCalls++
				require.NotEmpty(t, call.Negative.Rejected[0])
			}
		}
		require.Equal(t, 1, repairCalls, "repair must run under negative conditioning")
		changed := false
		for _, section := range repaired.Sections {
			if section.CommittedCandidateID != originalCommitted[section.ID] {
				changed = true
			}
		}
		require.True(t, changed)
		require.False(t, coherenceVerdictPassed(repaired.Coherence))
	})

	t.Run("exhausted repair budget reports honest failed verdict [REQ:PS-P0-035]", func(t *testing.T) {
		s, gateway := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "repair-035-exhaust", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128},
			Composition: CompositionPolicy{SectionCount: 3, MaxRepairRounds: 2},
			Coherence:   CoherenceThresholds{MaxCrossSectionRepetition: 0.01},
		})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Exhausted repair", ProfileKey: "repair-035-exhaust"}, nil)
		require.NoError(t, err)
		require.Len(t, sectionPrompts(gateway), 5)
		require.Len(t, doc.SectionIDs, 3)
		require.False(t, coherenceVerdictPassed(doc.Coherence), "an exhausted budget must not claim coherence")
	})
}

var outlineCountPattern = regexp.MustCompile(`array of (\d+) sections`)

type variableOutlineGateway struct {
	*fakeGateway
	callLog []GatewayRequest
}

func (g *variableOutlineGateway) Generate(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	if strings.HasPrefix(req.Query, "Create a concise ordered outline") {
		g.callLog = append(g.callLog, req)
		match := outlineCountPattern.FindStringSubmatch(req.Query)
		count, _ := strconv.Atoi(match[1])
		return []GatewayCandidate{{Text: makeOutlineJSON(count), Provider: "fixture", Model: "fixture-model", CostMicros: 100}}, nil
	}
	return g.fakeGateway.Generate(ctx, req)
}

func newOutlineService(t *testing.T) (*Service, *variableOutlineGateway) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:prose-outline-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	gateway := &variableOutlineGateway{fakeGateway: &fakeGateway{}}
	return NewWithGateway(db, gateway), gateway
}

func makeOutlineJSON(count int) string {
	sections := make([]OutlineSection, count)
	for i := range sections {
		sections[i] = OutlineSection{Intent: fmt.Sprintf("Intent %d", i+1), Summary: fmt.Sprintf("Summary %d", i+1), TargetWords: 100}
	}
	raw, _ := json.Marshal(sections)
	return string(raw)
}

func gateForText(text string, constraints Constraints) Eligibility {
	return gate(textmetrics.Analyze(text, nil), constraints, text, gateInputs{})
}
