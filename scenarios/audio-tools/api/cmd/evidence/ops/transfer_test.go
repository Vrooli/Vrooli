package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTransferUsesOnlyPinnedCohorts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cohort.json")
	rows := filepath.Join(dir, "records.jsonl")
	f, err := os.Create(rows)
	require.NoError(t, err)
	encoder := json.NewEncoder(f)
	plans := []map[string]any{}
	conditions := map[string]string{"lab": "primary", "bar": "whisper", "quiet": "whisper", "desk": "ordinary", "empty": "background"}
	for i, c := range []string{"lab", "bar", "quiet", "desk", "empty"} {
		ref := "one two"
		if c == "empty" {
			ref = ""
		}
		if c == "quiet" {
			ref = "one two three four five"
		}
		wav := writeFixture(t, dir, c+".wav", goodToneSamples(1500, 220+float64(i), 0))
		hash, err := digestFile(wav)
		require.NoError(t, err)
		plans = append(plans, map[string]any{"condition": c, "case_key": c, "audio_sha256": hash, "reference_text": ref, "no_target": c == "empty", "source_id": c})
		for _, route := range []string{"base", "new"} {
			r := ProducerRecord{
				AudioPath: wav, AudioSHA256: hash, Job: "dictate", CaseKey: c, Condition: c,
				ReferenceText: ref, NoTarget: c == "empty", Producer: "decoder", RecordID: c + route,
				RouteID: route, Fingerprint: route, Platform: "linux/amd64", Completed: true, HypothesisText: ref,
			}
			if route == "new" && c == "bar" {
				r.HypothesisText = "one"
			}
			if route == "new" && c == "empty" {
				r.HypothesisText = "hi"
			}
			require.NoError(t, encoder.Encode(r))
		}
	}
	require.NoError(t, f.Close())
	write := func() ComparisonOptions {
		b, e := json.Marshal(map[string]any{"baseline": "base", "routes": map[string]string{"base": "base", "new": "new"}, "platform": "linux/amd64", "cases": plans, "transfer_cohorts": conditions})
		require.NoError(t, e)
		require.NoError(t, os.WriteFile(path, b, 0600))
		pin, e := digestFile(path)
		require.NoError(t, e)
		return ComparisonOptions{TransferSHA256: pin}
	}
	opts := write()
	out, err := opts.CompareDictation(path, rows)
	require.NoError(t, err)
	require.Equal(t, opts.TransferSHA256, out.Transfer.ManifestSHA)
	require.Equal(t, 2, out.Transfer.Sources["whisper"])
	require.Equal(t, 1./7, out.Transfer.Metrics["new"]["word_error_rate.whisper"])
	require.Equal(t, 1., out.Transfer.Metrics["new"]["false_insertion_rate.background"])
	require.Equal(t, 0., out.Transfer.Metrics["base"]["false_insertion_rate.background"])
	var parsed cohort
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(body, &parsed))
	parsed.Cases[1].Audio = parsed.Cases[0].Audio
	_, err = parsed.transferReport(out.Conditions, opts.TransferSHA256)
	require.ErrorContains(t, err, "repeated audio")
	conditions["bar"] = "ordinary"
	write()
	_, err = opts.CompareDictation(path, rows)
	require.ErrorContains(t, err, "digest mismatch")
	conditions["bar"] = "whisper"
	plans[1]["source_id"] = "desk"
	_, err = write().CompareDictation(path, rows)
	require.ErrorContains(t, err, "crosses")
	plans[1]["source_id"] = "bar"
	conditions["empty"] = "ordinary"
	_, err = write().CompareDictation(path, rows)
	require.ErrorContains(t, err, "target status")
	conditions["empty"] = "background"
	conditions["desk"] = "primary"
	_, err = write().CompareDictation(path, rows)
	require.ErrorContains(t, err, "no observations")
}
