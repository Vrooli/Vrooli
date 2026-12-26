package ops

import (
	. "audio-tools/internal/evidence"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSelectionRuleEmbeddedIsValidAndLexicographic(t *testing.T) {
	rule := DefaultRule()
	require.NoError(t, VerifyRuleBytes(RuleSchema()))
	require.Equal(t, "none", rule.Arithmetic)
	require.Equal(t, "median", rule.Aggregation)
	require.Equal(t, "route_id_asc", rule.TieBreak)
	require.True(t, rule.Fallback.AlwaysMarkedDegraded)
	require.Equal(t, 4, len(rule.Ranking))
	require.Contains(t, string(RuleSchema()), `"arithmetic": "none"`)
	for job, criteria := range rule.Ranking {
		for _, c := range criteria {
			require.NotContains(t, strings.ToLower(c.Metric), "naturalness", "job %s must not rank naturalness", job)
		}
	}
}

func TestSelectionRuleRejectsForbiddenShapes(t *testing.T) {
	base := RuleSchema()
	var generic map[string]any
	require.NoError(t, json.Unmarshal(base, &generic))

	encode := func(value map[string]any) []byte {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return raw
	}
	cases := map[string]func(map[string]any){
		"weights": func(m map[string]any) { m["weights"] = map[string]any{"wer": 0.7} },
		"multiplier": func(m map[string]any) {
			m["ranking"].(map[string]any)["dictate"].([]any)[0].(map[string]any)["multiplier"] = 2
		},
		"arithmetic": func(m map[string]any) { m["arithmetic"] = "weighted_sum" },
		"naturalness_ranked": func(m map[string]any) {
			m["ranking"].(map[string]any)["speak"] = []any{map[string]any{"metric": "naturalness_floor", "direction": "desc"}}
		},
		"missing_job": func(m map[string]any) { delete(m["ranking"].(map[string]any), "clone") },
		"silent_fallback": func(m map[string]any) {
			fb := m["fallback"].(map[string]any)
			fb["always_marked_degraded"] = false
		},
		"weighted_key_nested": func(m map[string]any) {
			m["operator_picks"].(map[string]any)["score_coefficient"] = 3
		},
	}
	for name, mutate := range cases {
		var copyMap map[string]any
		require.NoError(t, json.Unmarshal(base, &copyMap))
		mutate(copyMap)
		err := VerifyRuleBytes(encode(copyMap))
		require.Error(t, err, "negative control %s must be rejected", name)
	}
}

func TestSelectionRuleNoWeightsOrMultiplicationInRawData(t *testing.T) {
	raw := strings.ToLower(string(RuleSchema()))
	for _, forbidden := range []string{`"weights"`, `"weight"`, `"multiplier"`, `"multiply"`, `"coefficient"`, `"weighted_sum"`} {
		require.NotContains(t, raw, forbidden)
	}
}
