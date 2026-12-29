package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestComparisonDiagnosticsAggregateAndBlind(t *testing.T) {
	raw := `{"cases":[
		{"case_id":"one","passed":false,"metrics":{"base_passed":0},"notes":"base: number, qualification, date or code changed; candidate: number, qualification, date or code changed"},
		{"case_id":"two","passed":false,"metrics":{"base_passed":0},"notes":"base: privacy or consent statement changed; candidate: privacy or consent statement changed"},
		{"case_id":"three","passed":false,"metrics":{"base_passed":0},"notes":"base: insufficient shared vocabulary for a constrained rewrite; candidate: insufficient shared vocabulary for a constrained rewrite"},
		{"case_id":"four","passed":false,"metrics":{"base_passed":0},"notes":"base: insufficient shared vocabulary for a constrained rewrite; candidate: number, qualification, date or code changed"}
	]}`
	var result evaluation
	require.NoError(t, json.Unmarshal([]byte(raw), &result))
	require.Len(t, result.Cases, 4)
	require.NotNil(t, result.Cases[0].BasePassed)
	require.False(t, *result.Cases[0].BasePassed)
	diagnostics, ok := result.diagnostics()
	require.True(t, ok)
	require.Equal(t, 4, diagnostics.Evaluated)
	require.Equal(t, 0, diagnostics.BothPassed)
	require.Equal(t, 4, diagnostics.NeitherPassed)
	require.Equal(t, 0, diagnostics.Split)
	require.Equal(t, []comparisonIssueCount{
		{Code: "facts", Count: 2},
		{Code: "consent", Count: 1},
		{Code: "vocabulary", Count: 2},
	}, diagnostics.Issues)
	encoded := encode(diagnostics)
	require.NotContains(t, encoded, "case_id")
	require.NotContains(t, encoded, "notes")
	require.NotContains(t, encoded, "base")
	require.NotContains(t, encoded, "candidate")

	// Missing outcome data omits diagnostics rather than reporting zero.
	var incomplete evaluation
	require.NoError(t, json.Unmarshal([]byte(`{"cases":[{"case_id":"one","passed":true}]}`), &incomplete))
	_, ok = incomplete.diagnostics()
	require.False(t, ok)
}

func TestComparisonDiagnosticsSplitAndOther(t *testing.T) {
	raw := `{"cases":[
		{"case_id":"one","passed":true,"base_passed":false,"notes":"base: output contains slop phrase: delve into; candidate: reworded with matching anchors"},
		{"case_id":"two","passed":false,"base_passed":true,"notes":"base: exact match; candidate: menu path, emphasized label or link changed"}
	]}`
	var result evaluation
	require.NoError(t, json.Unmarshal([]byte(raw), &result))
	diagnostics, ok := result.diagnostics()
	require.True(t, ok)
	require.Equal(t, 2, diagnostics.Evaluated)
	require.Equal(t, 2, diagnostics.Split)
	require.Equal(t, 0, diagnostics.BothPassed)
	require.Equal(t, 0, diagnostics.NeitherPassed)
	require.Equal(t, []comparisonIssueCount{
		{Code: "format", Count: 1},
		{Code: "other", Count: 1},
	}, diagnostics.Issues)
}
