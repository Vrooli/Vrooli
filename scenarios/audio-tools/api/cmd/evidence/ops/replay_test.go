package ops

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/evidence"
	"github.com/stretchr/testify/require"
)

func TestReplayDictation(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "replay.json")
	out := filepath.Join(dir, "report")
	pin := func(pcm []byte) string {
		wav := audioformat.WAVFromCanonicalPCM(pcm)
		id := fmt.Sprintf("%x", sha256.Sum256(wav))
		require.NoError(t, os.WriteFile(filepath.Join(dir, id+".wav"), wav, 0600))
		return id
	}
	speech := pin(bytes.Repeat([]byte{0, 8}, 16000))
	silence := pin(make([]byte, 32000))
	spec := fmt.Sprintf(`{"runtime_label":"fixture","baseline":"a",
 "arms":{"a":{"max_segment_ms":15000,"history_words":20},"b":{"max_segment_ms":30000,"history_words":0}},
 "cases":[{"case_key":"one","condition":"room","audio_sha256":"%s","reference_text":"go","source_id":"recording"},
 {"case_key":"two","condition":"room","audio_sha256":"%s","no_target":true}]}`, speech, silence)
	require.NoError(t, os.WriteFile(plan, []byte(spec), 0600))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/asr" || r.Method != "POST" {
			t.Error("unexpected request")
		}
		fmt.Fprint(w, `{"text":"go"}`)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	report, err := ReplayDictation(t.Context(), plan, dir, out, port)
	require.NoError(t, err)
	require.Equal(t, int32(2), calls.Load())
	for _, route := range []string{"a", "b"} {
		row := report.Conditions["room"][route]
		require.Equal(t, 1, row.Exact)
		require.Equal(t, 1, row.Controls)
		require.Zero(t, row.Insertions)
		require.Nil(t, row.P95Ms)
		require.Len(t, row.Cases, 2)
		require.Equal(t, 1, report.BySource["recording"][route].Variants)
	}
	again, err := (ComparisonOptions{PairedCases: true}).CompareDictation(filepath.Join(out, "cohort.json"), filepath.Join(out, "producers.jsonl"))
	require.NoError(t, err)
	require.Equal(t, report, again)
	_, err = ReplayDictation(t.Context(), plan, dir, out, port)
	require.ErrorIs(t, err, os.ErrExist)
	require.NoError(t, os.WriteFile(filepath.Join(dir, speech+".wav"), []byte("changed"), 0600))
	_, err = ReplayDictation(t.Context(), plan, dir, out+"-tamper", port)
	require.ErrorContains(t, err, "digest mismatch")
	require.Equal(t, int32(2), calls.Load())
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(spec), &config))
	arms := config["arms"].(map[string]any)
	arms["b"] = arms["a"]
	b, err := json.Marshal(config)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(plan, b, 0600))
	_, err = ReplayDictation(t.Context(), plan, dir, out+"-dup", port)
	require.ErrorContains(t, err, "repeated route")
}

func TestReplayRejectsNoncanonicalWAV(t *testing.T) {
	b := audioformat.WAVFromPCM16Mono(make([]byte, 200), 8000)
	p := filepath.Join(t.TempDir(), "wrong.wav")
	require.NoError(t, os.WriteFile(p, b, 0600))
	_, err := replayPCM(p, fmt.Sprintf("%x", sha256.Sum256(b)))
	require.ErrorContains(t, err, "canonical")
}

func TestReplayFailureAfterPartialIsNeverScored(t *testing.T) {
	dir := t.TempDir()
	b := audioformat.WAVFromCanonicalPCM(bytes.Repeat([]byte{0, 8}, 40000))
	digest := fmt.Sprintf("%x", sha256.Sum256(b))
	require.NoError(t, os.WriteFile(filepath.Join(dir, digest+".wav"), b, 0600))
	spec := fmt.Sprintf(`{"runtime_label":"fixture","baseline":"a",
 "arms":{"a":{"max_segment_ms":2000,"history_words":0},"b":{"max_segment_ms":15000,"history_words":0}},
 "cases":[{"case_key":"one","condition":"test","audio_sha256":"%s","reference_text":"go now"}]}`, digest)
	plan, out := filepath.Join(dir, "plan.json"), filepath.Join(dir, "replay")
	require.NoError(t, os.WriteFile(plan, []byte(spec), 0600))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 2 {
			fmt.Fprint(w, `{"text":""}`)
			return
		}
		fmt.Fprint(w, `{"text":"go"}`)
	}))
	defer srv.Close()
	report, err := ReplayDictation(t.Context(), plan, dir, out, srv.Listener.Addr().(*net.TCPAddr).Port)
	require.Nil(t, report)
	require.ErrorContains(t, err, "final audio remains uncommitted")
	path := filepath.Join(out, "producers.jsonl")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	d := json.NewDecoder(bytes.NewReader(raw))
	var failed, complete ProducerRecord
	require.NoError(t, d.Decode(&failed))
	require.NoError(t, d.Decode(&complete))
	require.False(t, failed.Completed)
	require.Equal(t, "go", failed.HypothesisText)
	require.True(t, complete.Completed)
	_, err = EvaluateProducerRecord(evidence.SensorConfig{}, failed)
	require.ErrorContains(t, err, "failed stream")
	_, err = CompareDictation(filepath.Join(out, "cohort.json"), path)
	require.ErrorContains(t, err, "incomplete attempt")
}

func TestReplayVocabularyReachesOnlyLongSegments(t *testing.T) {
	dir := t.TempDir()
	const hint = "Pan, docs slash note dot md."
	var cases []map[string]string
	for _, samples := range []int{16000, 40000} {
		wav := audioformat.WAVFromCanonicalPCM(bytes.Repeat([]byte{0, 8}, samples))
		key := fmt.Sprintf("%x", sha256.Sum256(wav))
		require.NoError(t, os.WriteFile(filepath.Join(dir, key+".wav"), wav, 0600))
		cases = append(cases, map[string]string{"case_key": fmt.Sprint(samples), "audio_sha256": key, "condition": "mixed", "reference_text": "go"})
	}
	arms := map[string]any{"a": map[string]any{"max_segment_ms": 15000, "history_words": 20}, "b": map[string]any{"max_segment_ms": 15000, "history_words": 20, "initial_prompt": hint}}
	plan := filepath.Join(dir, "plan")
	save := func() {
		b, err := json.Marshal(map[string]any{"runtime_label": "local", "baseline": "a", "arms": arms, "cases": cases})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(plan, b, 0600))
	}
	save()
	var calls, matched atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if q := r.URL.Query(); q.Has("prompt") || q.Has("initial_prompt") {
			t.Error("prompt leaked into URL")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		if r.FormValue("initial_prompt") == hint {
			matched.Add(1)
		}
		fmt.Fprint(w, `{"text":"go"}`)
	}))
	defer srv.Close()
	out := filepath.Join(dir, "out")
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	_, err := ReplayDictation(t.Context(), plan, dir, out, port)
	require.NoError(t, err)
	require.Equal(t, int32(4), calls.Load())
	require.Equal(t, int32(1), matched.Load())
	for _, file := range []string{"cohort.json", "producers.jsonl"} {
		data, err := os.ReadFile(filepath.Join(out, file))
		require.NoError(t, err)
		require.NotContains(t, string(data), hint)
		if file == "producers.jsonl" {
			require.Equal(t, 1, bytes.Count(data, []byte(`"prompt_prefix_matches":1`)))
		}
	}
	arms["b"].(map[string]any)["initial_prompt"] = "   "
	save()
	_, err = ReplayDictation(t.Context(), plan, dir, out+"-blank", port)
	require.ErrorContains(t, err, "initial_prompt")
	require.Equal(t, int32(4), calls.Load())
}

func TestReplayPauseComparison(t *testing.T) {
	dir := t.TempDir()
	speech := bytes.Repeat([]byte{0, 8}, 16000)
	wav := audioformat.WAVFromCanonicalPCM(bytes.Join([][]byte{speech, make([]byte, 64000), speech}, nil))
	digest := fmt.Sprintf("%x", sha256.Sum256(wav))
	require.NoError(t, os.WriteFile(filepath.Join(dir, digest+".wav"), wav, 0600))
	plan := filepath.Join(dir, "plan")
	spec := fmt.Sprintf(`{"runtime_label":"fixture","baseline":"a","arms":{"a":{"max_segment_ms":15000,"history_words":20},"b":{"max_segment_ms":15000,"history_words":20,"decode_pause_ms":800}},"cases":[{"case_key":"gap","condition":"test","audio_sha256":"%s","reference_text":"go go"}]}`, digest)
	require.NoError(t, os.WriteFile(plan, []byte(spec), 0600))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"text":"go go"}`) }))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	out := filepath.Join(dir, "report")
	_, err := ReplayDictation(t.Context(), plan, dir, out, port)
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(out, "producers.jsonl"))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"decoder_samples":64000`)
	require.Contains(t, string(raw), `"decoder_samples":44800`)
	require.Equal(t, 1, bytes.Count(raw, []byte(`"decoder_omissions"`)))
	require.Contains(t, string(raw), `"decoder_omissions":[{"provider_call":1,"start_sample":22400,"end_sample":41600}]`)
	require.Equal(t, 2, bytes.Count(raw, []byte(`"provider_calls":1`)))
	t.Run("quiet onset outside pre-roll", func(t *testing.T) {
		quiet := bytes.Repeat([]byte{1, 0}, 32000)
		input := audioformat.WAVFromCanonicalPCM(append(quiet, speech...))
		key := fmt.Sprintf("%x", sha256.Sum256(input))
		require.NoError(t, os.WriteFile(filepath.Join(dir, key+".wav"), input, 0600))
		for _, start := range []int{19199, 19200} {
			labeled := fmt.Sprintf(`{"required_speech":{"%s":[{"start_sample":%d,"end_sample":32001}]},%s`, key, start, bytes.ReplaceAll([]byte(spec[1:]), []byte(digest), []byte(key)))
			require.NoError(t, os.WriteFile(plan, []byte(labeled), 0600))
			folder := fmt.Sprintf("%s-onset-%d", out, start)
			_, err := ReplayDictation(t.Context(), plan, dir, folder, port)
			if start == 19200 {
				require.NoError(t, err)
				continue
			}
			require.ErrorContains(t, err, "2 incomplete stream attempts")
			raw, err := os.ReadFile(filepath.Join(folder, "producers.jsonl"))
			require.NoError(t, err)
			require.Equal(t, 2, bytes.Count(raw, []byte(`"segmenter_omissions":[{"start_sample":0,"end_sample":19200}]`)))
		}
	})

	// The mocked recognizer always emits the correct answer. A single
	// omitted required sample must still invalidate the compact comparison.
	for _, tc := range []struct {
		name       string
		start, end int
		problem    string
	}{
		{"left", 22399, 22400, ""}, {"right", 41600, 41601, ""},
		{"lost", 22399, 22401, "removed required speech"},
		{"past-end", 63999, 64001, "invalid required_speech"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			labeled := fmt.Sprintf(`{"required_speech":{"%s":[{"start_sample":%d,"end_sample":%d}]},%s`, digest, tc.start, tc.end, spec[1:])
			require.NoError(t, os.WriteFile(plan, []byte(labeled), 0600))
			folder := out + "-" + tc.name
			result, err := ReplayDictation(t.Context(), plan, dir, folder, port)
			if tc.problem == "" {
				require.NoError(t, err)
				return
			}
			require.Nil(t, result)
			require.ErrorContains(t, err, tc.problem)
			if tc.name == "lost" {
				_, err = CompareDictation(filepath.Join(folder, "cohort.json"), filepath.Join(folder, "producers.jsonl"))
				require.ErrorContains(t, err, "incomplete attempt")
			}
		})
	}
	bad := bytes.Replace([]byte(spec), []byte(":800"), []byte(":1200"), 1)
	require.NoError(t, os.WriteFile(plan, bad, 0600))
	_, err = ReplayDictation(t.Context(), plan, dir, out+"-bad", port)
	require.ErrorContains(t, err, "decode_pause_ms")
}

func TestReplayCoverage(t *testing.T) {
	var p replayProbe
	p.segment(0, 20)
	p.segment(15, 30)
	p.segment(31, 40)
	p.recordGapTo(45)
	require.Equal(t, []replaySpan{{30, 31}, {40, 45}}, p.gaps)
	require.False(t, p.omits([]replaySpan{{0, 30}, {31, 40}}))
	require.True(t, p.omits([]replaySpan{{29, 32}}))
	require.True(t, p.omits([]replaySpan{{44, 45}}))

	var silent replayProbe
	silent.recordGapTo(45)
	require.True(t, silent.omits([]replaySpan{{0, 1}}))
}
