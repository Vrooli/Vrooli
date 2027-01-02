package ops

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"audio-tools/internal/evidence"
	"github.com/stretchr/testify/require"
)

func TestApplyDictationPinsDeclaredTransforms(t *testing.T) {
	plan, ok := evidence.DefaultServingRoutes().Resolve("dictation-dictionary-v5")
	require.True(t, ok)
	run := func() (DictationDrafts, error) {
		b, err := json.Marshal(map[string]any{"contract": plan, "texts": []string{"1. Test.\n2. Ship.", "version 1. 2. 3"}})
		require.NoError(t, err)
		return ApplyDictation(bytes.NewReader(b))
	}
	result, err := run()
	require.NoError(t, err)
	require.True(t, result.Declared)
	require.Equal(t, plan.SHA256(), result.ContractSHA256)
	require.Equal(t, []string{"1. Test.\n2. Ship.", "version 1.2.3"}, result.Texts)
	plan.Dictionary[0].To = "another spelling"
	_, err = run()
	require.ErrorContains(t, err, "differs")
	plan.RouteID = "unregistered"
	_, err = run()
	require.ErrorContains(t, err, "digest")
	_, err = ApplyDictation(strings.NewReader(`{"texts":["foo"],"reference":"secret"}`))
	require.ErrorContains(t, err, "unknown field")
}

func TestApplyDictationFiltersDraftsWithoutLabelsOrServingContract(t *testing.T) {
	result, err := ApplyDictation(strings.NewReader(`{"text_policy":true,"texts":["", "Thanks for watching.", "Meet me tomorrow."]}`))
	require.NoError(t, err)
	require.True(t, result.TextPolicy)
	require.False(t, result.Declared)
	require.Empty(t, result.ContractSHA256)
	require.Equal(t, []string{"", "", "Meet me tomorrow."}, result.Texts)
	for _, invalid := range []string{
		`{"texts":["x"]}`, `{"text_policy":true,"texts":[]}`,
		`{"contract":{},"text_policy":true,"texts":["x"]}`,
		`{"text_policy":true,"texts":["x"],"reference":"held"}`,
		`{"text_policy":true,"texts":["x"]} {}`,
	} {
		_, err := ApplyDictation(strings.NewReader(invalid))
		require.Error(t, err)
	}
}
