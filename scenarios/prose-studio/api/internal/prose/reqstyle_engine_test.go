package prose

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
	_ "modernc.org/sqlite"
)

type reqstyleGateway struct {
	responses []GatewayCandidate
	calls     []GatewayRequest
}

func (g *reqstyleGateway) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, req)
	if g.responses == nil {
		return nil, errors.New("reqstyle fixture has no responses")
	}
	return append([]GatewayCandidate(nil), g.responses...), nil
}

var reqstyleDBUnsafe = regexp.MustCompile(`[^A-Za-z0-9]+`)

func newReqstyleService(t *testing.T, gw Gateway) *Service {
	t.Helper()
	if gw == nil {
		gw = &reqstyleGateway{responses: []GatewayCandidate{{Text: "A concrete draft.", Provider: "fixture", Model: "fixture-model"}}}
	}
	name := reqstyleDBUnsafe.ReplaceAllString(t.Name(), "_")
	db, err := sql.Open("sqlite", "file:reqstyle-"+name+"?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	return NewWithGateway(db, gw)
}

func TestStyleRecordAndResolution(t *testing.T) {
	t.Run("persists versioned fields and merges declarations in order [REQ:PS-P0-001]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{
			Key: "base", Exemplars: []string{"base exemplar"}, Directives: []string{"base directive"},
			AntiPatterns: []string{"hype drift"}, Lexicon: []string{"proof"},
			Targets: map[string]float64{"mattr": 0.6}, AxisDefaults: map[string]string{"tone": "plain", "venue": "blog"},
		})
		require.NoError(t, err)
		_, err = s.CreateStyle(ctx, Style{
			Key: "child", Parent: "base", Exemplars: []string{"child exemplar"}, Directives: []string{"child directive"},
			AntiPatterns: []string{"voice drift"}, Lexicon: []string{"builder"},
			Targets: map[string]float64{"mattr": 0.6}, AxisDefaults: map[string]string{"tone": "direct", "length": "short"},
		})
		require.NoError(t, err)

		resolved, err := s.resolveStyle(ctx, "child", map[string]bool{})
		require.NoError(t, err)
		require.Equal(t, "child", resolved.Key)
		require.Equal(t, 1, resolved.Version)
		require.Equal(t, []string{"base exemplar", "child exemplar"}, resolved.Exemplars)
		require.Equal(t, []string{"base directive", "child directive"}, resolved.Directives)
		require.Equal(t, []string{"hype drift", "voice drift"}, resolved.AntiPatterns)
		require.Equal(t, []string{"proof", "builder"}, resolved.Lexicon)
		require.InDelta(t, 0.6, resolved.Targets["mattr"], 1e-9)
		require.Equal(t, map[string]string{"tone": "direct", "venue": "blog", "length": "short"}, resolved.AxisDefaults)

		_, err = s.CreateStyle(ctx, Style{Key: "child", Version: 2, Parent: "base", Directives: []string{"second version"}})
		require.NoError(t, err)
		latest, err := s.latestStyle(ctx, "child")
		require.NoError(t, err)
		require.Equal(t, 2, latest.Version)
		require.Equal(t, []string{"second version"}, latest.Directives)
		var versions int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM prose_records WHERE kind='style' AND record_key='child'`).Scan(&versions))
		require.Equal(t, 2, versions)
	})

	t.Run("detects single-parent extends cycles at write time [REQ:PS-P0-001]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{Key: "a", Parent: "b"})
		require.ErrorContains(t, err, "not found")
		_, err = s.CreateStyle(ctx, Style{Key: "b"})
		require.NoError(t, err)
		_, err = s.CreateStyle(ctx, Style{Key: "a", Parent: "b"})
		require.NoError(t, err)
		_, err = s.CreateStyle(ctx, Style{Key: "b", Parent: "a"})
		require.ErrorContains(t, err, "style extends cycle")
	})

	t.Run("reports conflict naming both contributing versions [REQ:PS-P0-001]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{Key: "seed", Targets: map[string]float64{"mattr": 0.5}})
		require.NoError(t, err)
		_, err = s.CreateStyle(ctx, Style{Key: "wider", Parent: "seed", Targets: map[string]float64{"mattr": 0.9}})
		require.NoError(t, err)
		_, err = s.resolveStyle(ctx, "wider", map[string]bool{})
		require.ErrorIs(t, err, ErrStyleResolutionConflict)
		require.Contains(t, err.Error(), "seed@1")
		require.Contains(t, err.Error(), "wider@1")
		require.Contains(t, err.Error(), "mattr")

		_, err = s.CreateStyle(ctx, Style{Key: "direction-base", Targets: map[string]float64{"mattr": 0.5}, TargetDirections: map[string]string{"mattr": "at_least"}})
		require.NoError(t, err)
		_, err = s.CreateStyle(ctx, Style{Key: "direction-child", Parent: "direction-base", Targets: map[string]float64{"mattr": 0.5}, TargetDirections: map[string]string{"mattr": "at_most"}})
		require.NoError(t, err)
		_, err = s.resolveStyle(ctx, "direction-child", map[string]bool{})
		require.ErrorIs(t, err, ErrStyleResolutionConflict)
		require.Contains(t, err.Error(), "direction-base@1")
		require.Contains(t, err.Error(), "direction-child@1")
		require.Contains(t, err.Error(), "comparators")
	})
}

func TestStyleVersionImmutability(t *testing.T) {
	t.Run("freezes committed style version and refuses mutation by name [REQ:PS-P0-002]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{Key: "voice", Directives: []string{"keep it concrete"}})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{Key: "profile", StyleRefs: []string{"voice"}})
		require.NoError(t, err)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "profile", Query: "write a line", IncludeCandidates: true})
		require.NoError(t, err)
		require.NotNil(t, out.Selected)
		_, err = s.SessionAction(ctx, "commit", out.Session.ID, out.Selected.ID)
		require.NoError(t, err)

		var frozen int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT frozen FROM prose_records WHERE kind='style' AND record_key='voice' AND version=1`).Scan(&frozen))
		require.Equal(t, 1, frozen)

		_, err = s.CreateStyle(ctx, Style{Key: "voice", Directives: []string{"mutated"}})
		require.ErrorContains(t, err, "frozen")
		require.ErrorContains(t, err, "create a new version")
		stored, err := s.latestStyle(ctx, "voice")
		require.NoError(t, err)
		require.Equal(t, []string{"keep it concrete"}, stored.Directives)

		_, err = s.CreateStyle(ctx, Style{Key: "voice", Version: 1, Directives: []string{"overwrite"}})
		require.ErrorContains(t, err, "already exists")
		_, err = s.CreateStyle(ctx, Style{Key: "voice", Version: 2, Directives: []string{"new version"}})
		require.NoError(t, err)
		latest, err := s.latestStyle(ctx, "voice")
		require.NoError(t, err)
		require.Equal(t, 2, latest.Version)
		require.Equal(t, []string{"new version"}, latest.Directives)
	})
}

func TestTextConformanceReporting(t *testing.T) {
	t.Run("reports targets met or missed and anti-pattern spans [REQ:PS-P0-003]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{
			Key: "conformance", Targets: map[string]float64{"mattr": 0.0, "type_token_ratio": 1.1},
			AntiPatterns: []string{"hype drift"}, Lexicon: []string{"evidence"},
		})
		require.NoError(t, err)
		text := "Evidence supports this claim. Avoid hype drift."
		report, err := s.Conformance(ctx, "conformance", text)
		require.NoError(t, err)
		require.Equal(t, "conformance", report["style"])
		require.Equal(t, 1, report["version"])
		require.Equal(t, false, report["targets_met"])

		verdicts, ok := report["verdicts"].(map[string]map[string]any)
		require.True(t, ok)
		require.Equal(t, true, verdicts["mattr"]["met"])
		require.Equal(t, false, verdicts["type_token_ratio"]["met"])
		missed, ok := report["missed"].(map[string]float64)
		require.True(t, ok)
		require.Contains(t, missed, "type_token_ratio")
		require.NotContains(t, missed, "mattr")

		spans, ok := report["anti_pattern_spans"].([]textmetrics.Span)
		require.True(t, ok)
		require.Len(t, spans, 1)
		start := strings.Index(text, "hype drift")
		require.Equal(t, start, spans[0].Start)
		require.Equal(t, start+len("hype drift"), spans[0].End)
		require.Equal(t, "hype drift", spans[0].Text)
		require.Equal(t, "hype drift", spans[0].Term)
		preferred, ok := report["preferred_lexicon_spans"].([]textmetrics.Span)
		require.True(t, ok)
		require.NotEmpty(t, preferred)

		_, err = s.CreateStyle(ctx, Style{Key: "clean", Targets: map[string]float64{"mattr": 0.0}})
		require.NoError(t, err)
		clean, err := s.Conformance(ctx, "clean", "Concrete evidence supports the claim.")
		require.NoError(t, err)
		require.Equal(t, true, clean["targets_met"])
	})
}
