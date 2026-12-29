package models

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvaluationDiagnosticsFailClosed(t *testing.T) {
	for name, raw := range map[string]string{
		"missing passed":       `{"cases":[{"case_id":"one","metrics":{"base_passed":0},"notes":""}]}`,
		"missing base metrics": `{"cases":[{"case_id":"one","passed":false,"notes":""}]}`,
		"invalid base pass":    `{"cases":[{"case_id":"one","passed":false,"metrics":{"base_passed":0.5},"notes":""}]}`,
		"duplicate case":       `{"cases":[{"case_id":"one","passed":true,"metrics":{"base_passed":1}},{"case_id":"one","passed":true,"metrics":{"base_passed":1}}]}`,
		"generation error":     `{"cases":[{"case_id":"one","passed":false,"metrics":{"base_passed":0},"notes":"base: privacy or consent statement changed; candidate error: timeout"}]}`,
		"missing failure note": `{"cases":[{"case_id":"one","passed":false,"metrics":{"base_passed":1},"notes":""}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var result evaluation
			require.NoError(t, json.Unmarshal([]byte(raw), &result))
			_, ok := result.diagnostics()
			require.False(t, ok)
		})
	}
}

func TestEvaluationDiagnosticsLive(t *testing.T) {
	path := os.Getenv("PROSE_STUDIO_DIAGNOSTICS_FILE")
	if path == "" {
		t.Skip("set PROSE_STUDIO_DIAGNOSTICS_FILE to a redacted evaluation.json")
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var result evaluation
	require.NoError(t, json.Unmarshal(raw, &result))
	diagnostics, ok := result.diagnostics()
	require.True(t, ok)
	t.Logf("redacted evaluation diagnostics: %+v", diagnostics)
	require.Equal(t, comparisonDiagnostics{
		Evaluated:     14,
		BothPassed:    0,
		NeitherPassed: 14,
		Split:         0,
		Issues: []comparisonIssueCount{
			{Code: "facts", Count: 7},
			{Code: "consent", Count: 4},
			{Code: "vocabulary", Count: 3},
			{Code: "format", Count: 1},
		},
	}, diagnostics)
}
