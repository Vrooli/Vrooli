package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type reqsessionGateway struct {
	calls     []GatewayRequest
	effective int
	source    string
	factory   func(req GatewayRequest, call int) []GatewayCandidate
}

func (g *reqsessionGateway) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, req)
	if g.factory != nil {
		return g.factory(req, len(g.calls)), nil
	}
	out := make([]GatewayCandidate, req.K)
	for i := range out {
		text := fmt.Sprintf("Measured draft %d option %d.", len(g.calls), i)
		out[i] = reqsessionCandidate(text, g.effectiveCap(req), g.effectiveSource())
	}
	return out, nil
}

func (g *reqsessionGateway) effectiveCap(req GatewayRequest) int {
	if g.effective > 0 {
		return g.effective
	}
	return req.MaxOutputTokens
}

func (g *reqsessionGateway) effectiveSource() string {
	if g.source != "" {
		return g.source
	}
	return "profile"
}

func reqsessionCandidate(text string, effective int, source string) GatewayCandidate {
	return GatewayCandidate{
		Text: text, Provider: "fixture", Model: "fixture-model",
		InputTokens: 12, OutputTokens: 8, CostMicros: 25,
		TemperatureSupport: "supported", MaxOutputTokensEffective: effective,
		MaxOutputTokensSource: source,
	}
}

var reqsessionUnsafe = regexp.MustCompile(`[^A-Za-z0-9]+`)

func newReqsessionService(t *testing.T, gw Gateway) *Service {
	t.Helper()
	if gw == nil {
		gw = &reqsessionGateway{}
	}
	name := reqsessionUnsafe.ReplaceAllString(t.Name(), "_")
	db, err := sql.Open("sqlite", "file:reqsession_"+name+"?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	return NewWithGateway(db, gw)
}

func reqsessionPayload(t *testing.T, s *Service, table, id string) string {
	t.Helper()
	var raw string
	require.NoError(t, s.db.QueryRow("SELECT payload FROM "+table+" WHERE id=?", id).Scan(&raw))
	return raw
}

func TestSessionAppendOnlyHistory(t *testing.T) {
	t.Run("records append-only rounds and derivations and supports every session action [REQ:PS-P0-014]", func(t *testing.T) {
		gw := &reqsessionGateway{}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "history-profile", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2}, Budget: Budget{MaxOutputTokens: 128},
		})
		require.NoError(t, err)
		first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "history-profile", Query: "opening", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, first.Candidates, 2)
		originalRound := reqsessionPayload(t, s, "prose_rounds", first.Round.ID)
		originalCandidate := reqsessionPayload(t, s, "prose_candidates", first.Candidates[0].ID)

		pinned, err := s.SessionAction(ctx, "pin", first.Session.ID, first.Candidates[0].ID)
		require.NoError(t, err)
		require.Equal(t, []string{first.Candidates[0].ID}, pinned.Pinned)
		unpinned, err := s.SessionAction(ctx, "unpin", first.Session.ID, first.Candidates[0].ID)
		require.NoError(t, err)
		require.Empty(t, unpinned.Pinned)
		rejected, err := s.SessionAction(ctx, "reject", first.Session.ID, first.Candidates[1].ID)
		require.NoError(t, err)
		require.Equal(t, []string{first.Candidates[1].ID}, rejected.Rejected)

		rerolled, err := s.Reroll(ctx, first.Session.ID, true)
		require.NoError(t, err)
		require.NotEqual(t, first.Round.ID, rerolled.Round.ID)
		require.Equal(t, []string{first.Round.ID, rerolled.Round.ID}, rerolled.Session.RoundIDs)
		require.Equal(t, originalRound, reqsessionPayload(t, s, "prose_rounds", first.Round.ID))

		refined, err := s.SessionAction(ctx, "refine", first.Session.ID, first.Candidates[0].ID)
		require.NoError(t, err)
		require.NotContains(t, refined.Pinned, first.Candidates[1].ID)
		require.Len(t, refined.Pinned, 1)
		derivedID := refined.Pinned[0]
		require.NotEqual(t, first.Candidates[0].ID, derivedID)
		var derived Candidate
		require.NoError(t, s.loadJSON(ctx, "prose_candidates", derivedID, &derived))
		require.Equal(t, []string{first.Candidates[0].ID}, derived.DerivedFrom)
		require.NotNil(t, derived.Transform)
		require.Equal(t, first.Candidates[0].ID, derived.Transform.SourceCandidate)
		require.Equal(t, first.Round.ID, derived.RoundID)
		require.Equal(t, originalRound, reqsessionPayload(t, s, "prose_rounds", first.Round.ID))
		require.Equal(t, originalCandidate, reqsessionPayload(t, s, "prose_candidates", first.Candidates[0].ID))

		committed, err := s.SessionAction(ctx, "commit", first.Session.ID, first.Candidates[0].ID)
		require.NoError(t, err)
		require.Equal(t, "committed", committed.Status)

		second, err := s.Generate(ctx, GenerateRequest{ProfileKey: "history-profile", Query: "second opening", IncludeCandidates: true})
		require.NoError(t, err)
		require.NotEqual(t, first.Session.ID, second.Session.ID)
		abandoned, err := s.SessionAction(ctx, "abandon", second.Session.ID, "")
		require.NoError(t, err)
		require.Equal(t, "abandoned", abandoned.Status)
		_, err = s.SessionAction(ctx, "refine", second.Session.ID, second.Candidates[0].ID)
		require.ErrorContains(t, err, "cannot refine abandoned session")
	})
}

func TestRerollWithNegativeConditioning(t *testing.T) {
	t.Run("regenerates only unpinned slots conditioned on pinned and rejected sets [REQ:PS-P0-015]", func(t *testing.T) {
		gw := &reqsessionGateway{}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "reroll-profile", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 3}, Budget: Budget{MaxOutputTokens: 128},
		})
		require.NoError(t, err)
		first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "reroll-profile", Query: "write an opening", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, first.Candidates, 3)
		_, err = s.SessionAction(ctx, "pin", first.Session.ID, first.Candidates[0].ID)
		require.NoError(t, err)
		_, err = s.SessionAction(ctx, "reject", first.Session.ID, first.Candidates[1].ID)
		require.NoError(t, err)
		originalRound := reqsessionPayload(t, s, "prose_rounds", first.Round.ID)

		second, err := s.Reroll(ctx, first.Session.ID, true)
		require.NoError(t, err)
		require.Len(t, second.Candidates, 2, "reroll must draw only the unpinned slots")
		require.Len(t, gw.calls, 2)
		require.Equal(t, 2, gw.calls[1].K)
		require.Equal(t, []string{first.Candidates[0].Text}, gw.calls[1].Negative.Pinned)
		require.Equal(t, []string{first.Candidates[1].Text}, gw.calls[1].Negative.Rejected)
		require.Equal(t, []string{first.Candidates[0].Text}, second.Round.NegativeContext.Pinned)
		require.Equal(t, []string{first.Candidates[1].Text}, second.Round.NegativeContext.Rejected)
		require.Equal(t, first.Session.ID, second.Session.ID)
		require.Equal(t, []string{first.Candidates[0].ID}, second.Session.Pinned)
		require.Equal(t, []string{first.Candidates[1].ID}, second.Session.Rejected)
		require.Equal(t, originalRound, reqsessionPayload(t, s, "prose_rounds", first.Round.ID))

		allPinned, err := s.Generate(ctx, GenerateRequest{ProfileKey: "reroll-profile", Query: "all pinned", IncludeCandidates: true})
		require.NoError(t, err)
		for _, candidate := range allPinned.Candidates {
			_, err = s.SessionAction(ctx, "pin", allPinned.Session.ID, candidate.ID)
			require.NoError(t, err)
		}
		_, err = s.Reroll(ctx, allPinned.Session.ID, true)
		require.ErrorContains(t, err, "all candidate slots are pinned")
	})
}

func TestSingleCallAgentPath(t *testing.T) {
	t.Run("returns one policy-decided result and hides candidates unless requested [REQ:PS-P0-016]", func(t *testing.T) {
		gw := &reqsessionGateway{}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "agent-profile", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2}, Budget: Budget{MaxOutputTokens: 128},
		})
		require.NoError(t, err)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "agent-profile", Query: "draft a line"})
		require.NoError(t, err)
		require.NotNil(t, out.Selected)
		require.Empty(t, out.Candidates)
		require.NotEmpty(t, out.Session.ID)
		require.Equal(t, out.Session.ID, out.Round.SessionID)
		require.Equal(t, []string{out.Round.ID}, out.Session.RoundIDs)
		var stored int
		require.NoError(t, s.db.QueryRow("SELECT COUNT(*) FROM prose_candidates WHERE json_extract(payload,'$.round_id')=?", out.Round.ID).Scan(&stored))
		require.Equal(t, 2, stored, "the single-call path still uses the session round path")
		require.Equal(t, "profile", out.Selected.Provenance.MaxOutputTokensSource)

		withCandidates, err := s.Generate(ctx, GenerateRequest{ProfileKey: "agent-profile", Query: "draft another line", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, withCandidates.Candidates, 2)
		require.NotNil(t, withCandidates.Selected)
		require.Equal(t, withCandidates.Candidates[0].ID, withCandidates.Selected.ID, "take_first selection decides the single result")

		resumed, err := s.Generate(ctx, GenerateRequest{ProfileKey: "agent-profile", Query: "continue", SessionID: withCandidates.Session.ID})
		require.NoError(t, err)
		require.Equal(t, withCandidates.Session.ID, resumed.Session.ID)
		require.Len(t, resumed.Session.RoundIDs, 2)
		require.Empty(t, resumed.Candidates)
	})
}

func TestMachineGenerationDisclosure(t *testing.T) {
	t.Run("stamps provenance at birth and frames no surface by detector score [REQ:PS-P0-017]", func(t *testing.T) {
		gw := &reqsessionGateway{}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "direct-disclosure", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2}, Budget: Budget{MaxOutputTokens: 128},
		})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{
			Key: "vs-disclosure", Mode: "agent", SelectionPolicy: "threshold_then_rarest",
			Sampler: Sampler{Kind: "vs_standard", K: 2, Tau: 0.2}, Budget: Budget{MaxOutputTokens: 128},
		})
		require.NoError(t, err)
		direct, err := s.Generate(ctx, GenerateRequest{ProfileKey: "direct-disclosure", Query: "direct", IncludeCandidates: true})
		require.NoError(t, err)
		vs, err := s.Generate(ctx, GenerateRequest{ProfileKey: "vs-disclosure", Query: "verbalized", IncludeCandidates: true})
		require.NoError(t, err)
		derived, err := s.TransformCandidate(ctx, direct.Candidates[0].ID, "simplification", map[string]any{"target_words": 12})
		require.NoError(t, err)
		for _, candidate := range append(append(direct.Candidates, vs.Candidates...), derived) {
			require.True(t, candidate.Provenance.MachineGenerated)
			require.Equal(t, "machine_generated", candidate.Provenance.Disclosure)
		}
		reqsessionNoDetectorScoreFraming(t, s)
	})
}

func reqsessionNoDetectorScoreFraming(t *testing.T, s *Service) {
	t.Helper()
	forbidden := []string{"detector score", "ai-detection score", "human score", "quality score"}
	registry, err := json.Marshal(s.Registry())
	require.NoError(t, err)
	for _, phrase := range forbidden {
		require.NotContains(t, strings.ToLower(string(registry)), phrase)
	}
	root := "../../.."
	manifestBytes, err := readFileRelative(root, "cli/manifest.json")
	require.NoError(t, err)
	uiBytes, err := readFileRelative(root, "ui/src/i18n/locales/en.json")
	require.NoError(t, err)
	for _, phrase := range forbidden {
		require.NotContains(t, strings.ToLower(string(manifestBytes)), phrase)
		require.NotContains(t, strings.ToLower(string(uiBytes)), phrase)
	}
}

func TestSelectionRecordingWithoutLearning(t *testing.T) {
	t.Run("records a selection event on every commit and nothing reads it [REQ:PS-P0-018]", func(t *testing.T) {
		gw := &reqsessionGateway{}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "selection-profile", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2}, Budget: Budget{MaxOutputTokens: 128},
		})
		require.NoError(t, err)
		first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "selection-profile", Query: "first commit", IncludeCandidates: true})
		require.NoError(t, err)
		require.NotNil(t, first.Selected)
		measurements, err := json.Marshal(first.Selected.Measurements)
		require.NoError(t, err)
		_, err = s.SessionAction(ctx, "commit", first.Session.ID, first.Selected.ID)
		require.NoError(t, err)

		var event SelectionEvent
		require.NoError(t, s.loadJSON(ctx, "prose_selection_events", reqsessionEventID(t, s, first.Session.ID), &event))
		require.Equal(t, first.Session.ID, event.SessionID)
		require.Equal(t, first.Selected.ID, event.CandidateID)
		require.Equal(t, first.Round.CandidateIDs, event.ConsideredCandidateIDs)
		eventMeasurements, err := json.Marshal(event.Measurements)
		require.NoError(t, err)
		require.JSONEq(t, string(measurements), string(eventMeasurements))
		require.Equal(t, "lexical", event.DistanceBasis)
		require.False(t, event.CreatedAt.IsZero())

		first.Selected.Measurements = map[string]any{"changed": true}
		require.NoError(t, s.saveJSON(ctx, "prose_candidates", first.Selected.ID, first.Selected))
		var reloaded SelectionEvent
		require.NoError(t, s.loadJSON(ctx, "prose_selection_events", event.ID, &reloaded))
		reloadedMeasurements, err := json.Marshal(reloaded.Measurements)
		require.NoError(t, err)
		require.JSONEq(t, string(measurements), string(reloadedMeasurements), "the event keeps its choice-time snapshot")

		second, err := s.Generate(ctx, GenerateRequest{ProfileKey: "selection-profile", Query: "second commit", IncludeCandidates: true})
		require.NoError(t, err)
		_, err = s.SessionAction(ctx, "commit", second.Session.ID, second.Candidates[0].ID)
		require.NoError(t, err)
		var count int
		require.NoError(t, s.db.QueryRow("SELECT COUNT(*) FROM prose_selection_events").Scan(&count))
		require.Equal(t, 2, count)
		reqsessionSelectionEventsWriteOnly(t)
	})
}

func reqsessionEventID(t *testing.T, s *Service, sessionID string) string {
	t.Helper()
	var id string
	require.NoError(t, s.db.QueryRow(`SELECT id FROM prose_selection_events WHERE json_extract(payload,'$.session_id')=?`, sessionID).Scan(&id))
	return id
}

func reqsessionSelectionEventsWriteOnly(t *testing.T) {
	t.Helper()
	entries, err := readDirRelative(".", ".")
	require.NoError(t, err)
	for _, name := range entries {
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := readFileRelative(".", name)
		require.NoError(t, err)
		text := string(raw)
		if !strings.Contains(text, "prose_selection_events") && !strings.Contains(text, "SelectionEvent") {
			continue
		}
		require.Contains(t, []string{"schema.go", "sessions.go", "types.go"}, name, "only the writer may name selection events")
		if name == "sessions.go" {
			require.NotContains(t, text, "SELECT "+"id FROM prose_selection_events")
			require.NotContains(t, text, `loadJSON(ctx, "prose_selection_events"`)
		}
	}
}
