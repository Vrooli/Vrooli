package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestComparisonUnmarshalBasePassedFailsClosed(t *testing.T) {
	for name, raw := range map[string]string{
		"nested null":              `{"case_id":"one","passed":false,"metrics":{"base_passed":null},"notes":"base: privacy changed"}`,
		"nested malformed float":   `{"case_id":"one","passed":false,"metrics":{"base_passed":0.5},"notes":"base: privacy changed"}`,
		"nested malformed string":  `{"case_id":"one","passed":false,"metrics":{"base_passed":"0"},"notes":"base: privacy changed"}`,
		"nested malformed bool":    `{"case_id":"one","passed":false,"metrics":{"base_passed":false},"notes":"base: privacy changed"}`,
		"nested malformed metrics": `{"case_id":"one","passed":false,"metrics":[],"notes":"base: privacy changed"}`,
		"contradicts top true":     `{"case_id":"one","passed":false,"base_passed":true,"metrics":{"base_passed":0},"notes":"base: privacy changed"}`,
		"contradicts top false":    `{"case_id":"one","passed":true,"base_passed":false,"metrics":{"base_passed":1},"notes":"base: privacy changed"}`,
		"top malformed":            `{"case_id":"one","passed":false,"base_passed":"false","metrics":{"base_passed":0},"notes":"base: privacy changed"}`,
	} {
		t.Run(name, func(t *testing.T) {
			var result evaluation
			require.NoError(t, json.Unmarshal([]byte(`{"cases":[`+raw+`]}`), &result))
			require.Len(t, result.Cases, 1)
			require.Nil(t, result.Cases[0].BasePassed)
			require.Equal(t, "one", result.Cases[0].ID)
			require.Equal(t, "base: privacy changed", result.Cases[0].Notes)
			_, ok := result.diagnostics()
			require.False(t, ok)
		})
	}
	t.Run("method malformed", func(t *testing.T) {
		var result evaluation
		require.NoError(t, json.Unmarshal([]byte(`{"cases":[{"case_id":"one","passed":"false","metrics":{"base_passed":0},"notes":"base: privacy changed"}]}`), &result))
		require.NotNil(t, result.Cases[0].BasePassed)
		require.Nil(t, result.Cases[0].Passed)
		_, ok := result.diagnostics()
		require.False(t, ok)
	})
}

func TestComparisonUnmarshalBasePassedValidScores(t *testing.T) {
	for name, test := range map[string]struct {
		raw  string
		want bool
	}{
		"nested only false":   {`{"case_id":"one","passed":false,"metrics":{"base_passed":0},"notes":"base: privacy changed"}`, false},
		"nested only true":    {`{"case_id":"one","passed":false,"metrics":{"base_passed":1},"notes":"candidate: privacy changed"}`, true},
		"top only false":      {`{"case_id":"one","passed":false,"base_passed":false,"notes":"base: privacy changed"}`, false},
		"top only true":       {`{"case_id":"one","passed":false,"base_passed":true,"notes":"candidate: privacy changed"}`, true},
		"agreeing false":      {`{"case_id":"one","passed":false,"base_passed":false,"metrics":{"base_passed":0},"notes":"base: privacy changed"}`, false},
		"agreeing true":       {`{"case_id":"one","passed":false,"base_passed":true,"metrics":{"base_passed":1},"notes":"candidate: privacy changed"}`, true},
		"null top falls back": {`{"case_id":"one","passed":false,"base_passed":null,"metrics":{"base_passed":0},"notes":"base: privacy changed"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			var result evaluation
			require.NoError(t, json.Unmarshal([]byte(`{"cases":[`+test.raw+`]}`), &result))
			require.NotNil(t, result.Cases[0].BasePassed)
			require.Equal(t, test.want, *result.Cases[0].BasePassed)
			_, ok := result.diagnostics()
			require.True(t, ok)
		})
	}
}
