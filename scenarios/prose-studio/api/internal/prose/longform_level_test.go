package prose

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
)

func TestLongFormCompositionLevel(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "level-019", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
	require.NoError(t, err)

	doc, err := s.CreateDocument(ctx, Document{Title: "A leveled document", ProfileKey: "level-019"}, nil)
	require.NoError(t, err)
	require.Len(t, doc.SectionIDs, 3)

	t.Run("outline is an ordinary persisted committed candidate [REQ:PS-P0-019]", func(t *testing.T) {
		require.NotEmpty(t, doc.OutlineID)
		var outline Candidate
		require.NoError(t, s.loadJSON(ctx, "prose_candidates", doc.OutlineID, &outline))
		require.Equal(t, doc.OutlineID, outline.ID)
		require.Equal(t, doc.OutlineText, outline.Text)
		require.True(t, outline.Committed)
		require.True(t, outline.Eligibility.Eligible)
		require.NotNil(t, outline.Measurements, "an outline candidate must carry ordinary measurements")
		require.NotEmpty(t, outline.Provenance.Provider)
		var round Round
		require.NoError(t, s.loadJSON(ctx, "prose_rounds", outline.RoundID, &round))
		var session Session
		require.NoError(t, s.loadJSON(ctx, "prose_sessions", round.SessionID, &session))
		require.Contains(t, session.RoundIDs, round.ID)
		require.Contains(t, round.CandidateIDs, outline.ID)
	})

	t.Run("each section owns a full passage-level session [REQ:PS-P0-019]", func(t *testing.T) {
		seenSessions := map[string]bool{}
		for _, section := range doc.Sections {
			require.NotEmpty(t, section.SessionID)
			require.NotEmpty(t, section.CommittedCandidateID)
			seenSessions[section.SessionID] = true
			var session Session
			require.NoError(t, s.loadJSON(ctx, "prose_sessions", section.SessionID, &session))
			require.NotEmpty(t, session.RoundIDs)
			var committed Candidate
			require.NoError(t, s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &committed))
			require.NotEmpty(t, committed.RoundID)
			var round Round
			require.NoError(t, s.loadJSON(ctx, "prose_rounds", committed.RoundID, &round))
			require.Equal(t, section.SessionID, round.SessionID)
			require.Contains(t, session.RoundIDs, round.ID)
			require.NotEqual(t, doc.AssembledText, committed.Text, "a section candidate is a passage, not the assembled document")
		}
		require.Len(t, seenSessions, 3, "each section must have its own session")
	})

	t.Run("no whole-document candidate set is offered [REQ:PS-P0-019]", func(t *testing.T) {
		rows, err := s.db.QueryContext(ctx, "SELECT payload FROM prose_sessions")
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		sessions := 0
		for rows.Next() {
			var raw string
			require.NoError(t, rows.Scan(&raw))
			sessions++
			require.NotContains(t, raw, doc.AssembledText, "no session may carry the whole assembled document as a candidate")
		}
		require.NoError(t, rows.Err())
		require.Equal(t, 4, sessions, "long-form offers one outline set plus one set per section, never a whole-document set")
	})
}

func TestSectionContextAndBudget(t *testing.T) {
	t.Run("section profile inherits from the document profile [REQ:PS-P0-020]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "ctx-020-outline", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{Key: "ctx-020-section", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{Key: "ctx-020-doc", SectionProfileKey: "ctx-020-section", OutlineProfileKey: "ctx-020-outline"})
		require.NoError(t, err)

		doc, err := s.CreateDocument(ctx, Document{Title: "Inheriting profiles", ProfileKey: "ctx-020-doc"}, nil)
		require.NoError(t, err)
		require.Equal(t, "ctx-020-section@1", doc.SectionProfileVersion)
		require.Equal(t, "ctx-020-outline@1", doc.OutlineProfileVersion)
		require.Len(t, doc.Sections, 3)
		for _, section := range doc.Sections {
			require.Equal(t, "ctx-020-section", section.ProfileKey)
		}
	})

	t.Run("context snapshot names carried and summarized inputs [REQ:PS-P0-020]", func(t *testing.T) {
		s, gateway := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "ctx-020-budget", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128},
			ContextPolicy: ContextPolicy{FullTextTokenBudget: 1, SummarizeBeyond: 1},
			Composition:   CompositionPolicy{SectionCount: 3},
		})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Budgeted context", ProfileKey: "ctx-020-budget"}, nil)
		require.NoError(t, err)

		var first, last Section
		require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[0], &first))
		require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[2], &last))
		require.Equal(t, doc.OutlineID, first.Context.OutlineRef)
		require.Equal(t, doc.OutlineText, first.Context.OutlineText)
		require.Equal(t, []string{doc.Outline[1].Intent, doc.Outline[2].Intent}, first.Context.FollowingIntents)
		require.Equal(t, doc.SectionIDs[:2], last.Context.PriorSectionRefs)
		require.Empty(t, last.Context.FullTextSectionRefs, "a one-token policy must summarize every predecessor")
		require.Equal(t, doc.SectionIDs[:2], last.Context.SummarizedSectionRefs)
		require.Len(t, last.Context.SectionSummaries, 2)
		require.NotZero(t, last.Context.EstimatedTokens)
		require.NotEmpty(t, summaryRequests(gateway), "the declared context policy must drive summarisation")
	})

	t.Run("committed prior text and following intents reach section prompts [REQ:PS-P0-020]", func(t *testing.T) {
		s, gateway := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "ctx-020-prompt", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Prompted context", ProfileKey: "ctx-020-prompt"}, nil)
		require.NoError(t, err)

		var first Candidate
		require.NoError(t, s.loadJSON(ctx, "prose_candidates", doc.Sections[0].CommittedCandidateID, &first))
		prompts := sectionPrompts(gateway)
		require.Len(t, prompts, 3)
		require.Contains(t, prompts[0], doc.OutlineText)
		require.Contains(t, prompts[0], doc.Outline[1].Intent)
		require.Contains(t, prompts[1], first.Text)
	})
}

func summaryRequests(gateway *fakeGateway) []GatewayRequest {
	var out []GatewayRequest
	for _, call := range gateway.calls {
		if call.Role == "summarize.faithful" {
			out = append(out, call)
		}
	}
	return out
}

func TestFeasibilityBeforeWork(t *testing.T) {
	t.Run("static profile validation refuses a worst case above its ceiling [REQ:PS-P0-021]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "feasible-static", Budget: Budget{MaxOutputTokens: 100}, ContextPolicy: ContextPolicy{FullTextTokenBudget: 80, SummarizeBeyond: 80, DeclaredContextCeiling: 260}})
		require.NoError(t, err, "a ceiling equal to the profile worst case is feasible")
		_, err = s.CreateProfile(ctx, Profile{Key: "overflow-static", Budget: Budget{MaxOutputTokens: 100}, ContextPolicy: ContextPolicy{FullTextTokenBudget: 80, SummarizeBeyond: 80, DeclaredContextCeiling: 259}})
		require.ErrorIs(t, err, ErrContextInfeasible)
	})

	t.Run("dynamic section check refuses before provider dispatch [REQ:PS-P0-021]", func(t *testing.T) {
		s, gateway := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "feasible-dynamic", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 100},
			ContextPolicy: ContextPolicy{FullTextTokenBudget: 20, SummarizeBeyond: 20, DeclaredContextCeiling: 150},
			Composition:   CompositionPolicy{SectionCount: 3, SectionMaxOutputTokens: 100},
		})
		require.NoError(t, err)
		_, err = s.CreateDocument(ctx, Document{Title: "Too much assembled context", ProfileKey: "feasible-dynamic"}, nil)
		require.ErrorIs(t, err, ErrContextInfeasible)
		require.Len(t, gateway.calls, 1, "the outline ran, but the infeasible section never reached the provider")
	})

	t.Run("section feasibility check bounds query plus output cap [REQ:PS-P0-021]", func(t *testing.T) {
		profile := Profile{ContextPolicy: ContextPolicy{DeclaredContextCeiling: 120}, Sampler: Sampler{MaxOutputTokens: 100}}
		require.ErrorIs(t, validateSectionContextFeasibility(profile, strings.Repeat("x", 160)), ErrContextInfeasible)
		require.NoError(t, validateSectionContextFeasibility(profile, "short query"))
		require.NoError(t, validateSectionContextFeasibility(Profile{}, strings.Repeat("x", 10000)), "an undeclared ceiling refuses nothing")
	})
}

func TestDocumentCoherenceAndAssembly(t *testing.T) {
	t.Run("assembly measures repetition style conformance and drift [REQ:PS-P0-022]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{Key: "assembly-voice", Targets: map[string]float64{"mattr": 0}})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{Key: "assembly-022", StyleRefs: []string{"assembly-voice"}, Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Measured assembly", ProfileKey: "assembly-022"}, nil)
		require.NoError(t, err)

		texts := committedSectionTextsForTest(t, s, doc)
		scores := make([]float64, len(texts))
		for i, text := range texts {
			report, err := s.Conformance(ctx, "assembly-voice", text)
			require.NoError(t, err)
			scores[i] = conformanceScore(report)
		}
		coherence := doc.Coherence.(map[string]any)
		require.InDelta(t, textmetrics.CrossSectionRepetition(texts), coherence["cross_section_repetition"], 1e-9)
		require.InDelta(t, textmetrics.StyleDrift(scores), coherence["style_drift"], 1e-9)
		require.Contains(t, coherence["basis"], "CrossSectionRepetition")
		require.Contains(t, coherence["basis"], "StyleDrift")
	})

	t.Run("assembly returns ordered text plus structure and no presentation format [REQ:PS-P0-022]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		deliverables := t.TempDir()
		s.SetDeliverablesDir(deliverables)
		_, err := s.CreateProfile(ctx, Profile{Key: "assembly-022-order", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Ordered assembly", ProfileKey: "assembly-022-order"}, nil)
		require.NoError(t, err)

		texts := committedSectionTextsForTest(t, s, doc)
		require.Equal(t, strings.Join(texts, "\n\n"), doc.AssembledText)
		require.Len(t, doc.Sections, 3)
		for i, section := range doc.Sections {
			require.Equal(t, i, section.Position)
			require.Equal(t, doc.SectionIDs[i], section.ID)
		}
		require.NotContains(t, doc.AssembledText, "<html")
		entries, err := readDirectory(deliverables)
		require.NoError(t, err)
		require.Empty(t, entries, "assembly itself must write no presentation format")
	})
}

func committedSectionTextsForTest(t *testing.T, s *Service, doc Document) []string {
	t.Helper()
	ctx := context.Background()
	texts := make([]string, 0, len(doc.Sections))
	for _, section := range doc.Sections {
		var candidate Candidate
		require.NoError(t, s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &candidate))
		texts = append(texts, candidate.Text)
	}
	return texts
}

func readDirectory(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(entries))
	for i := range entries {
		out[i] = entries[i].Name()
	}
	return out, nil
}
