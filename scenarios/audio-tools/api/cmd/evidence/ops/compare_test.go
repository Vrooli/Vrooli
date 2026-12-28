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
	require.NotContains(t, string(data), "filter_floor")
	require.NotContains(t, string(data), "word_overlap")
	require.NotContains(t, string(data), "text_drift")
	drift, err := (ComparisonOptions{TextDrift: true, PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	require.Equal(t, &TextDrift{}, drift.Conditions["room"]["a"].TextDrift)
	candidate := drift.Conditions["room"]["b"]
	require.Equal(t, &TextDrift{Changed: 2, NormalizedChanged: 1}, candidate.TextDrift)
	changes := map[string]string{}
	for _, c := range candidate.Cases {
		changes[c.Key] = c.TextChange
	}
	require.Equal(t, map[string]string{"short": "normalized_text_changed", "long": "unchanged", "silence": "same_normalized_text"}, changes)
	overlap, err := (ComparisonOptions{WordOverlap: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	words := overlap.Conditions["room"]["b"].WordOverlap
	require.NotNil(t, words)
	require.Equal(t, 4, words.Both)
	require.Equal(t, 1, words.BaselineOnly)
	require.Zero(t, words.RouteOnly+words.Neither)
	bounded, err := (ComparisonOptions{PairedCases: true, FilterBound: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	require.Equal(t, 1, *bounded.Conditions["room"]["b"].FilterFloor)
	require.Equal(t, 0, *bounded.Conditions["room"]["a"].FilterFloor)
	for _, c := range bounded.Conditions["room"]["b"].Cases {
		if c.NoTarget {
			require.Nil(t, c.FilterFloor)
		} else {
			require.Equal(t, c.Errors, *c.FilterFloor)
		}
	}
	detailed, err := (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	zero := 0.0
	require.ElementsMatch(t, []CaseDifference{
		{Key: "short", Words: 1, Errors: 1, Substitutions: 1, ErrorDelta: 1, LatencyDeltaMs: &zero},
		{Key: "long", Words: 4, LatencyDeltaMs: &zero},
		{Key: "silence", NoTarget: true, Errors: 1, ErrorDelta: 1, LatencyDeltaMs: &zero},
	}, detailed.Conditions["room"]["b"].Cases)
	raw, err := json.Marshal(detailed)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "one two three")
	require.NotContains(t, string(raw), "stay")
	// Replacing a blank with unrelated words can leave edit distance unchanged.
	retry := slices.Clone(rows)
	for i, r := range retry {
		if r.CaseKey == "long" {
			retry[i].HypothesisText = ""
			if r.RouteID == "b" {
				retry[i].HypothesisText = "yeah it sounds good"
			}
		}
		if r.CaseKey == "short" && r.RouteID == "b" {
			retry[i].HypothesisText = "go home"
		}
	}
	_, err = run(retry)
	require.NoError(t, err)
	recovered, err := (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	room := recovered.Conditions["room"]
	require.Contains(t, room["a"].Cases, CaseDifference{Key: "long", Words: 4, Errors: 4, Deletions: 4, LatencyDeltaMs: &zero})
	require.Contains(t, room["b"].Cases, CaseDifference{Key: "long", Words: 4, Errors: 4, Substitutions: 4, LatencyDeltaMs: &zero})
	require.Contains(t, room["b"].Cases, CaseDifference{Key: "short", Words: 1, Errors: 1, ErrorDelta: 1, WordInsertions: 1, LatencyDeltaMs: &zero})
	// Annotation comes from the shared plan, never from a producer.
	for _, c := range cases {
		c["background_text"] = "Yeah it sounds good"
	}
	annotated, err := json.Marshal(map[string]any{"cases": cases, "platform": sample.Platform, "baseline": "a", "routes": map[string]string{"a": "fp-a", "b": "fp-b"}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(plan, annotated, 0600))
	traced, err := (ComparisonOptions{PairedCases: true, TextPolicy: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	for _, c := range traced.Conditions["room"]["b"].Cases {
		require.NotNil(t, c.Background)
		require.Equal(t, 2, c.Background.Eligible)
		if c.Key == "long" {
			require.Equal(t, 4, c.Background.Covered)
		} else {
			require.Zero(t, c.Background.Covered)
		}
	}
	payload, err := json.Marshal(traced)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "sounds good")
	require.NoError(t, os.WriteFile(plan, body, 0600))
	// A repeated phrase is diagnostic only. Keep its tokens out of reports.
	repeated := slices.Clone(rows)
	for i, r := range repeated {
		if r.CaseKey == "long" && r.RouteID == "b" {
			repeated[i].HypothesisText = "send it now Send it now!"
		}
	}
	plain, err := run(repeated)
	require.NoError(t, err)
	raw, err = json.Marshal(plain)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "repetition")
	paired, err := (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	raw, err = json.Marshal(paired)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "send it")
	require.Contains(t, string(raw), `"extra_copies":1`)
	require.NotContains(t, string(raw), "max_extra_copies")
	phrases, err := (ComparisonOptions{PhraseDeltas: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	raw, err = json.Marshal(phrases)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"max_extra_copies":1`)
	require.NotContains(t, string(raw), "send it")
	require.Equal(t, plain.Conditions["room"]["b"].Edits, paired.Conditions["room"]["b"].Edits)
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
	for _, condition := range []string{"quiet", "cafe", "bus"} {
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
				r.HypothesisText = map[string]string{
					"quiet": "stay here now",
					"cafe":  "stay here",
					"bus":   "stay",
				}[condition]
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
	require.Equal(t, &SourceComparison{Variants: 3, Better: 1, Worse: 2}, report.BySource["utterance"]["b"])
	require.Equal(t, &SourceComparison{Variants: 3}, report.BySource["utterance"]["a"])
	detailed, err := (ComparisonOptions{PairedCases: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	require.Equal(t, &RegressionCost{Total: 3, WorstVariant: 2}, detailed.BySource["utterance"]["b"].Regressions)
	require.Equal(t, &RegressionCost{}, detailed.BySource["utterance"]["a"].Regressions)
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

func TestDefaultTextPolicyReversesRawWin(t *testing.T) {
	dir := t.TempDir()
	plan, records := filepath.Join(dir, "plan.json"), filepath.Join(dir, "records.jsonl")
	r := dictateRecord(t, dir, "a", "room", "id", "", 42, "")
	r.Completed = true
	pin, err := digestFile(r.AudioPath)
	require.NoError(t, err)
	r.AudioSHA256 = pin
	routes := map[string]string{"a": "first", "b": "second"}
	var cases []map[string]any
	f, err := os.Create(records)
	require.NoError(t, err)
	enc := json.NewEncoder(f)
	for key, ref := range map[string]string{"speech": "save the file save the file save the file save the file save the file save the file save the file save the file", "noise": ""} {
		cases = append(cases, map[string]any{"case_key": key, "condition": "room", "audio_sha256": pin, "reference_text": ref, "no_target": ref == ""})
		for route, fp := range routes {
			row := r
			row.CaseKey, row.RecordID, row.RouteID, row.Fingerprint = key, key+route, route, fp
			row.NoTarget, row.ReferenceText, row.HypothesisText = ref == "", ref, ref
			if key == "speech" && route == "a" {
				row.HypothesisText = "save the file"
			}
			if key == "noise" && route == "b" {
				row.HypothesisText = "Thanks for watching!"
			}
			require.NoError(t, enc.Encode(row))
		}
	}
	require.NoError(t, f.Close())
	body, err := json.Marshal(map[string]any{"platform": r.Platform, "baseline": "a", "cases": cases, "routes": routes})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(plan, body, 0600))
	plain, err := CompareDictation(plan, records)
	require.NoError(t, err)
	require.Nil(t, plain.AfterTextPolicy)
	full, err := (ComparisonOptions{TextPolicy: true, PairedCases: true, TextDrift: true}).CompareDictation(plan, records)
	require.NoError(t, err)
	raw := full.Conditions["room"]["b"]
	require.Equal(t, 0, raw.Edits)
	require.Equal(t, 1, raw.Insertions)
	require.NotNil(t, raw.P95Ms)
	after := full.AfterTextPolicy.Conditions["room"]["b"]
	require.Equal(t, &TextDrift{Changed: 2, NormalizedChanged: 2}, raw.TextDrift)
	require.Equal(t, &TextDrift{Changed: 1, NormalizedChanged: 1}, after.TextDrift)
	require.Equal(t, 24, after.Edits)
	require.Equal(t, 0, after.Insertions)
	require.Nil(t, after.P95Ms)
	require.Equal(t, []string{"speech"}, after.Worse)
	require.Equal(t, []string{"speech"}, after.Empty)
	require.Nil(t, full.AfterTextPolicy.AfterTextPolicy)
	require.Nil(t, raw.Suppression)
	require.Equal(t, &SuppressionImpact{Speech: 1, ExactLost: 1, Added: 24}, after.Suppression["dominant_repetition"])
	require.Equal(t, &SuppressionImpact{Prevented: 1}, after.Suppression["known_phrase"])
	require.Len(t, after.Cases, 2)
	for _, c := range after.Cases {
		require.NotNil(t, c.PolicyDelta)
		if c.NoTarget {
			require.Equal(t, "known_phrase", c.Rule)
			require.Equal(t, -1, *c.PolicyDelta)
		} else {
			require.Equal(t, "dominant_repetition", c.Rule)
			require.Equal(t, 24, *c.PolicyDelta)
		}
	}
	require.Nil(t, full.AfterTextPolicy.Conditions["room"]["a"].Suppression["dominant_repetition"])
}

func TestSuppressionImpactSeparatesOpposingChangesAndControls(t *testing.T) {
	var scores comparison
	scores.addSuppression(outcome{rule: "dominant_repetition", rawErrors: 0, errors: 30}, false)
	scores.addSuppression(outcome{rule: "dominant_repetition", rawErrors: 45, errors: 15}, false)
	scores.addSuppression(outcome{rule: "dominant_repetition", rawErrors: 1, errors: 0}, true)
	scores.addSuppression(outcome{rule: "known_phrase", rawErrors: 1, errors: 1}, false)
	scores.addSuppression(outcome{errors: 55}, false)
	require.Equal(t, map[string]*SuppressionImpact{
		"dominant_repetition": {Speech: 2, ExactLost: 1, Added: 30, Removed: 30, Prevented: 1},
		"known_phrase":        {Speech: 1},
	}, scores.Suppression)
}

func TestTextDriftEqualErrors(t *testing.T) {
	var d TextDrift
	base := outcome{text: signature("Pay $150."), errors: 1}
	require.Equal(t, "same_normalized_text", d.add(base, outcome{text: signature("pay 150"), errors: 1}))
	require.Equal(t, "normalized_text_changed", d.add(base, outcome{text: signature("Pay $151."), errors: 1}))
	require.Equal(t, TextDrift{Changed: 2, NormalizedChanged: 1, EqualErrors: 2}, d)
}
