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
