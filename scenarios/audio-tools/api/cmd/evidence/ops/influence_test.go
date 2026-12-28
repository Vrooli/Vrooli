package ops

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSpeechInfluence(t *testing.T) {
	var plan cohort
	require.NoError(t, json.Unmarshal([]byte(`{"routes":{"trial":"id"},"cases":[
 {"source_id":"a","audio_sha256":"1"},{"source_id":"a","audio_sha256":"2"},
 {"source_id":"b","audio_sha256":"3"},{"source_id":"c","audio_sha256":"4"},
 {"no_target":true,"source_id":"noise"}]}`), &plan))
	groups := map[string]map[string]*SourceComparison{
		"a":     {"trial": {Variants: 2, ErrorDelta: -427}},
		"b":     {"trial": {ErrorDelta: 41}},
		"c":     {"trial": {ErrorDelta: 5}},
		"noise": {"trial": {NoTarget: true, ErrorDelta: 100}},
	}
	got, err := plan.speechInfluence(groups)
	require.NoError(t, err)
	require.Equal(t, SpeechInfluence{Sources: 3, EditDelta: -381, MinRemaining: -422, MaxRemaining: 46}, got["trial"])
	groups["a"]["trial"].ErrorDelta = 1
	got, err = plan.speechInfluence(groups)
	require.NoError(t, err)
	require.Equal(t, 46, got["trial"].MaxRemaining)
	plan.Cases[0].Source = ""
	_, err = plan.speechInfluence(groups)
	require.ErrorContains(t, err, "source_id")
	plan.Cases[0].Source = "a"
	plan.Cases[0].Audio = "3"
	_, err = plan.speechInfluence(groups)
	require.ErrorContains(t, err, "crosses")
	plan.Cases = plan.Cases[:2]
	delete(groups, "b")
	delete(groups, "c")
	_, err = plan.speechInfluence(groups)
	require.ErrorContains(t, err, "two speech sources")
}
