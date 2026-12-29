package ops

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"audio-tools/internal/evidence"
	"github.com/stretchr/testify/require"
)

func TestIsolatedReceiptRequiresOneMeasuredGeneration(t *testing.T) {
	dir := t.TempDir()
	cohort := filepath.Join(dir, "frozen.json")
	receipt := filepath.Join(dir, "receipt.json")
	raw := filepath.Join(dir, "first.stt.json")
	pins := map[string]string{}
	pin := func(path string, v any) string {
		data, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, data, 0600))
		pins[path] = fmt.Sprintf("%x", sha256.Sum256(data))
		return pins[path]
	}
	first := FrozenCase{Key: "first", AudioSHA256: "audio1", Reference: "First."}
	next := FrozenCase{Key: "next", AudioSHA256: "audio2", Reference: "Second."}
	inputs := []FrozenCase{first, next}
	id := pin(cohort, map[string]any{"scope": "software_regression", "cases": inputs})
	run := CPUReceipt{Schema: CPUReceiptSchema, Model: "model", Condition: "cpu", Platform: "linux/amd64", ModelSHA256: "weights", RuntimeSHA256: "runtime", Generation: "worker", Startup: 55, CohortSHA256: id, Cases: []CPUMeasurement{
		{Key: "first", AudioSHA256: "audio1", RawSHA256: "hash1", Sequence: 1, Latency: 32, Handler: 34},
		{Key: "next", AudioSHA256: "audio2", RawSHA256: "hash2", Sequence: 2, Latency: 22, Handler: 25},
	}}
	pin(receipt, run)
	q := &evidence.Qualification{Condition: "cpu", Mode: "cpu", Platform: "linux/amd64", BaseModel: "model", ModelSHA256: "weights", RuntimeSHA256: "runtime"}
	policy := map[string]string{"evidence_capture": "isolated_cpu", "managed_whisper_generation": "worker", "managed_whisper_sequence": "1"}
	makeSet := func() *captureSet {
		return &captureSet{pins: pins, frozen: inputs, inferences: map[string]bool{"worker/1": true}}
	}
	set := makeSet()
	require.NoError(t, set.verifyWorker(raw, "hash1", policy, first, 32, q))
	require.Error(t, set.verifyWorker(raw, "hash1", policy, first, 30, q))
	require.Error(t, set.verifyWorker(raw, "hash2", policy, next, 22, q))
	require.Error(t, set.verifyWorker(raw, "another", policy, first, 32, q))
	require.Error(t, set.verifyWorker(raw, "hash1", map[string]string{}, first, 32, q))
	policy["managed_whisper_sequence"] = "2"
	require.NoError(t, set.verifyWorker(raw, "hash2", policy, next, 22, q))
	policy["managed_whisper_generation"] = "restarted"
	require.Error(t, set.verifyWorker(raw, "hash2", policy, next, 22, q))
	policy["managed_whisper_generation"] = "worker"
	delete(pins, receipt)
	require.ErrorContains(t, makeSet().verifyWorker(raw, "hash2", policy, next, 22, q), "unverified")
	run.Cases = run.Cases[:1]
	pin(receipt, run)
	require.ErrorContains(t, makeSet().verifyWorker(raw, "hash1", policy, first, 32, q), "unverified")
	changed := makeSet()
	run.Cases = run.Cases[:2]
	pin(receipt, run)
	changed.frozen = []FrozenCase{next, first}
	require.ErrorContains(t, changed.verifyWorker(raw, "hash2", policy, next, 22, q), "input")
}
