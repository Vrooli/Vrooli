package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"audio-tools/internal/evidence"
	"github.com/stretchr/testify/require"
)

func TestCompareDictation(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.json")
	records := filepath.Join(dir, "records.jsonl")
	sample := dictateRecord(t, dir, "a", "room", "id", "", 42, "")
	sample.Completed = true
	pin, err := digestFile(sample.AudioPath)
	require.NoError(t, err)
	sample.AudioSHA256 = pin
	var rows []ProducerRecord
	var cases []map[string]any
	for key, ref := range map[string]string{"short": "go", "long": "one two three four", "silence": ""} {
		cases = append(cases, map[string]any{"case_key": key, "condition": "room", "audio_sha256": pin, "reference_text": ref, "no_target": ref == ""})
		for _, route := range []string{"a", "b"} {
			r := sample
			r.CaseKey = key
			r.RouteID = route
			r.Fingerprint = "fp-" + route
			r.RecordID = key + route
			r.ReferenceText = ref
			r.HypothesisText = ref
			r.NoTarget = ref == ""
			if route == "b" && key == "short" {
				r.HypothesisText = "stay"
			}
			if route == "b" && key == "silence" {
				r.HypothesisText = "..."
			}
			rows = append(rows, r)
		}
	}
	body, err := json.Marshal(map[string]any{"cases": cases, "platform": sample.Platform, "baseline": "a", "routes": map[string]string{"a": "fp-a", "b": "fp-b"}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(plan, body, 0600))
	run := func(rs []ProducerRecord) (*ComparisonReport, error) {
		f, err := os.Create(records)
		require.NoError(t, err)
		enc := json.NewEncoder(f)
		for _, r := range rs {
			require.NoError(t, enc.Encode(r))
		}
		require.NoError(t, f.Close())
		return CompareDictation(plan, records)
	}
	out, err := run(rows)
	require.NoError(t, err)
	data, err := json.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(data), "paired_cases")
	detailed, err := (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	zero := 0.0
	require.ElementsMatch(t, []CaseDifference{
		{Key: "short", Words: 1, Errors: 1, ErrorDelta: 1, LatencyDeltaMs: &zero},
		{Key: "long", Words: 4, LatencyDeltaMs: &zero},
		{Key: "silence", NoTarget: true, Errors: 1, ErrorDelta: 1, LatencyDeltaMs: &zero},
	}, detailed.Conditions["room"]["b"].Cases)
	raw, err := json.Marshal(detailed)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "one two three")
	require.NotContains(t, string(raw), "stay")
	// Reversing the producer order must not change pairing or delta sign.
	improved := append([]ProducerRecord(nil), rows...)
	for i, r := range improved {
		if r.CaseKey == "long" && r.RouteID == "a" {
			improved[i].HypothesisText = "one"
			improved[i].LatencyMs = 55
		}
	}
	slices.Reverse(improved)
	_, err = run(improved)
	require.NoError(t, err)
	details, err := (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	faster := -13.0
	require.Contains(t, details.Conditions["room"]["b"].Cases, CaseDifference{Key: "long", Words: 4, ErrorDelta: -3, LatencyDeltaMs: &faster})
	got := out.Conditions["room"]["b"]
	require.Equal(t, 42.0, *got.P95Ms)
	missingTiming := append([]ProducerRecord(nil), rows...)
	missingTiming[1].LatencyMs = 0
	untimed, err := run(missingTiming)
	require.NoError(t, err)
	require.Nil(t, untimed.Conditions["room"]["b"].P95Ms)
	detailed, err = (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	require.Nil(t, detailed.Conditions["room"]["b"].Cases[0].LatencyDeltaMs)
	require.Equal(t, 0.2, *got.WER)
	require.Equal(t, 1, got.Substitutions)
	require.Zero(t, got.WordInsertions)
	require.Empty(t, got.Empty)
	dropped := append([]ProducerRecord(nil), rows...)
	for i, r := range dropped {
		if r.RouteID == "b" && r.CaseKey == "long" {
			dropped[i].HypothesisText = "..."
		}
	}
	loss, err := run(dropped)
	require.NoError(t, err)
	b := loss.Conditions["room"]["b"]
	require.Equal(t, []string{"long"}, b.Empty)
	require.Equal(t, 4, b.Deletions)
	require.Equal(t, 5, b.Edits)
	require.Equal(t, 1, got.Insertions)
	require.Equal(t, 1, got.Exact)
	require.Equal(t, []string{"short", "silence"}, got.Worse)
	require.NotContains(t, string(data), "one two three")
	for _, incomplete := range [][]ProducerRecord{rows[1:], rows[2:], append(rows, rows[0])} {
		_, err := run(incomplete)
		require.Error(t, err)
	}
	for label, mutate := range map[string]func(*ProducerRecord){
		"mislabeled":      func(r *ProducerRecord) { r.ReferenceText += " drift" },
		"uncompleted":     func(r *ProducerRecord) { r.Completed = false },
		"model drift":     func(r *ProducerRecord) { r.Fingerprint = "other" },
		"audio pin drift": func(r *ProducerRecord) { r.AudioSHA256 = "wrong" },
		"platform":        func(r *ProducerRecord) { r.Platform = "other" },
		"duplicate take":  func(r *ProducerRecord) { r.RecordID = rows[1].RecordID },
		"duplicate route": func(r *ProducerRecord) { r.RouteID = rows[1].RouteID; r.Fingerprint = rows[1].Fingerprint },
	} {
		t.Run(label, func(t *testing.T) {
			changed := append([]ProducerRecord(nil), rows...)
			mutate(&changed[0])
			_, err := run(changed)
			require.Error(t, err)
		})
	}
	require.NoError(t, os.WriteFile(sample.AudioPath, []byte("substitution"), 0600))
	_, err = run(rows)
	require.ErrorContains(t, err, "digest mismatch")
}

func TestEvaluateAbsentSpeaker(t *testing.T) {
	r := dictateRecord(t, t.TempDir(), "a", "room", "missing", "", 50, "")
	r.ReferenceText = ""
	r.NoTarget = true
	_, err := EvaluateProducerRecord(evidence.DefaultSensors(), r)
	require.ErrorContains(t, err, "completed attempt")
	r.Completed = true
	empty := filepath.Join(t.TempDir(), "empty.wav")
	require.NoError(t, os.WriteFile(empty, nil, 0600))
	bad := r
	bad.AudioPath = empty
	_, err = EvaluateProducerRecord(evidence.DefaultSensors(), bad)
	require.ErrorContains(t, err, "empty take audio")
	result, err := EvaluateProducerRecord(evidence.DefaultSensors(), r)
	require.NoError(t, err)
	require.Nil(t, result.Dictation)
	for _, reading := range result.Readings {
		if reading.Metric == "false_insertion" {
			require.True(t, reading.Passed)
			return
		}
	}
	t.Fatal("no absent speaker reading")
}

func TestSourceComparisonRetainsOpposingChanges(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.json")
	records := filepath.Join(dir, "records.jsonl")
	f, err := os.Create(records)
	require.NoError(t, err)
	enc := json.NewEncoder(f)
	routes := map[string]string{"a": "first", "b": "second"}
	var cases []map[string]any
	for _, condition := range []string{"quiet", "cafe"} {
		sample := dictateRecord(t, dir, "a", condition, condition, "go", 10, "")
		sample.Completed = true
		sample.ReferenceText = "go"
		sample.AudioSHA256, err = digestFile(sample.AudioPath)
		require.NoError(t, err)
		cases = append(cases, map[string]any{"source_id": "utterance", "case_key": sample.CaseKey, "condition": condition, "audio_sha256": sample.AudioSHA256, "reference_text": "go"})
		for route, fp := range routes {
			r := sample
			r.RecordID += route
			r.RouteID, r.Fingerprint = route, fp
			if (condition == "quiet") == (route == "a") {
				r.HypothesisText = "stay"
			}
			require.NoError(t, enc.Encode(r))
		}
	}
	require.NoError(t, f.Close())
	compare := func() (*ComparisonReport, error) {
		body, err := json.Marshal(map[string]any{"cases": cases, "platform": "linux/amd64", "baseline": "a", "routes": routes})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(plan, body, 0600))
		return CompareDictation(plan, records)
	}
	report, err := compare()
	require.NoError(t, err)
	require.Equal(t, &SourceComparison{Variants: 2, Better: 1, Worse: 1}, report.BySource["utterance"]["b"])
	require.Equal(t, &SourceComparison{Variants: 2}, report.BySource["utterance"]["a"])
	cases[1]["reference_text"] = "stop"
	_, err = compare()
	require.ErrorContains(t, err, "inconsistent reference")
	cases[1]["reference_text"] = "go"
	cases[1]["no_target"] = true
	_, err = compare()
	require.ErrorContains(t, err, "inconsistent reference")
}

func TestCompareDictationAcrossPlatforms(t *testing.T) {
	dir := t.TempDir()
	plan, records := filepath.Join(dir, "plan.json"), filepath.Join(dir, "records.jsonl")
	sample := dictateRecord(t, dir, "a", "quiet", "clip", "go", 11, "")
	sample.Completed = true
	sample.ReferenceText = "go"
	pin, err := digestFile(sample.AudioPath)
	require.NoError(t, err)
	sample.AudioSHA256 = pin
	routes := map[string]string{"a": "first", "b": "second"}
	platforms := map[string]string{"a": "linux/amd64", "b": "linux/amd64-vulkan"}
	f, err := os.Create(records)
	require.NoError(t, err)
	enc := json.NewEncoder(f)
	for route, fp := range routes {
		r := sample
		r.RecordID += route
		r.RouteID, r.Fingerprint, r.Platform = route, fp, platforms[route]
		if route == "b" {
			r.HypothesisText = "stop"
		}
		require.NoError(t, enc.Encode(r))
	}
	require.NoError(t, f.Close())
	run := func(platform string, declared map[string]string) (*ComparisonReport, error) {
		body, err := json.Marshal(map[string]any{"cases": []map[string]any{{"case_key": sample.CaseKey, "condition": "quiet", "audio_sha256": pin, "reference_text": "go"}}, "baseline": "a", "routes": routes, "platform": platform, "route_platforms": declared})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(plan, body, 0600))
		return (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	}
	out, err := run("", platforms)
	require.NoError(t, err)
	require.Equal(t, "cross_platform_accuracy", out.Scope)
	require.Equal(t, 1, out.Conditions["quiet"]["b"].Cases[0].ErrorDelta)
	body, err := json.Marshal(out)
	require.NoError(t, err)
	require.Contains(t, string(body), `"route_platforms":{"a":"linux/amd64","b":"linux/amd64-vulkan"}`)
	require.NotContains(t, string(body), "latency")
	for _, bad := range []map[string]string{{}, {"a": "linux/amd64"}, {"a": "linux/amd64", "b": "other"}, {"a": "linux/amd64", "b": "linux/amd64-vulkan", "c": "other"}} {
		_, err = run("", bad)
		require.Error(t, err)
	}
	_, err = run("linux/amd64", platforms)
	require.Error(t, err)
}
