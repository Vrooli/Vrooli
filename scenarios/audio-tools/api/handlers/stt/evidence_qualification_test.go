package stt

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audio-tools/cmd/evidence/ops"
	"audio-tools/internal/evidence"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

func fixtureWorker(model string) *activityedge.WhisperInferenceIdentity {
	return &activityedge.WhisperInferenceIdentity{OwnerPID: 42, Generation: strings.Repeat("d", 64),
		SelectedModelArtifact: strings.TrimPrefix(model, "whisper-") + "-model",
		SelectedModelSHA256:   fmt.Sprintf("%x", sha256.Sum256([]byte(model))), RuntimeSHA256: strings.Repeat("a", 64)}
}

type controlFixture struct {
	dir, db, lock, result string
	report                map[string]any
}

func (f controlFixture) write(t *testing.T, path string, data any) map[string]string {
	t.Helper()
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	return map[string]string{"path": path, "sha256": fmt.Sprintf("%x", sha256.Sum256(raw))}
}

// Exercise the real ingest, lock verifier and positive transition against
// isolated SQLite stores. Synthetic worker responses test policy only.
func newControl(t *testing.T, dir, route string, latency float64, mutate ...func(map[string]any)) controlFixture {
	t.Helper()
	prefix := filepath.Join(dir, route)
	f := controlFixture{dir: dir, db: prefix + ".db", lock: prefix + ".lock", result: prefix + ".result"}
	source, err := evidence.Open(f.db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = source.Close() })
	_, err = source.DB().Exec("PRAGMA synchronous=OFF")
	require.NoError(t, err)
	base, version := route, route+"@v1"
	plan, declared := evidence.DefaultServingRoutes().Resolve(route)
	if declared {
		base, version = plan.BaseModel, plan.Version
	}
	id := fixtureWorker(base)
	var cases, compared []map[string]any
	var files []map[string]string
	for i, text := range []string{"He hurt his wrist.", "Do you know where it is?", "Leave the grant invoice alone.", "Ship version 2.4.1."} {
		key := fmt.Sprintf("locked-%d", i)
		path := filepath.Join(dir, key+".wav")
		samples := make([]float64, 12000)
		for j := range samples {
			samples[j] = 0.23 * math.Sin(2*math.Pi*float64(220+i)*float64(j)/16000)
		}
		audio := evidence.WAVFromSamples(samples, 16000)
		require.NoError(t, os.WriteFile(path, audio, 0600))
		hash := fmt.Sprintf("%x", sha256.Sum256(audio))
		cases = append(cases, map[string]any{"case_key": key, "reference": text, "audio_path": path, "audio_sha256": hash, "source_kind": "first_party_control"})
		raw := text
		if declared && i == 3 {
			raw = "Ship version 2. 4. 1."
		}
		measured := latency + float64(i)
		observed := time.Now().UTC().Format(time.RFC3339Nano)
		frame := map[string]any{
			"provider_tier": "PROVIDER_TIER_LOCAL", "audio_sha256": hash, "observed_at": observed,
			"model_id": base, "provider_id": "whisper-stt", "text": raw, "latency_ms": measured, "policy_details": map[string]string{
				"managed_whisper_selected_model_sha256": id.SelectedModelSHA256, "managed_whisper_runtime_sha256": id.RuntimeSHA256,
				"managed_whisper_generation": fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(i%2)))),
				"managed_whisper_sequence":   fmt.Sprint(i/2 + 1),
				"managed_whisper_mode":       "cpu", "evidence_condition": "cpu", "evidence_platform": evidenceHostPlatform(),
			},
		}
		if i == 0 {
			for _, fn := range mutate {
				fn(frame)
			}
		}
		capture := f.write(t, prefix+"-"+key+".json", frame)
		files = append(files, capture)
		phase := "warm"
		if i < 2 {
			phase = "cold"
		}
		metadata := map[string]any{"candidate_version": version, "raw_capture": capture["path"], "raw_capture_sha256": capture["sha256"],
			"raw_text": raw, "reference_text": text, "hypothesis_text": text, "phase": phase}
		if declared {
			metadata["serving_contract_sha256"] = plan.SHA256()
		}
		result, err := ops.IngestProducerRecord(t.Context(), source, evidence.DefaultSensors(), ops.ProducerRecord{
			Producer: "stt.transcribe", Completed: true, RecordID: route + "-" + key, Job: evidence.JobDictate, CaseKey: key, RouteID: route,
			Platform: evidenceHostPlatform(), Condition: "cpu", AudioPath: path, AudioSHA256: hash, ReferenceText: text, HypothesisText: text,
			LatencyMs: measured, Metadata: metadata, ObservedAt: observed,
		})
		require.NoError(t, err)
		require.True(t, result.Passed)
		compared = append(compared, map[string]any{"case_key": key, "reference_text": text, "hypothesis_text": text, "take_id": result.TakeID, "accepted": true, "critical": 0})
	}
	require.NoError(t, source.Close())
	raw, err := os.ReadFile(f.db)
	require.NoError(t, err)
	db := map[string]string{"path": f.db, "sha256": fmt.Sprintf("%x", sha256.Sum256(raw))}
	frozen := f.write(t, filepath.Join(dir, "cases.json"), map[string]any{"scope": "software_regression", "cases": cases})
	tier := f.write(t, filepath.Join(dir, "tier.json"), map[string]any{"id": "isolated-regression"})
	lock := f.write(t, f.lock, map[string]any{"schema": "audio-tools.evidence-lock/v1", "files": append(files, db, frozen, tier)})
	f.report = map[string]any{"schema": "audio-tools.control-result/v2", "scope": "fixed_reference", "decision": "keep", "promoted": false,
		"job": "dictate", "version": version, "route_id": route, "platform": evidenceHostPlatform(), "condition": "cpu", "critic": "critic:au5-dictation-v4",
		"comparisons": len(cases), "accepted": len(cases), "acceptance_rate": 1, "critical_defects": 0, "requires_review": 0, "cases": compared, "frozen_cases": frozen,
		"evidence_db": db, "tier_file": tier, "lock": lock}
	f.write(t, f.result, f.report)
	return f
}

func (f controlFixture) importInto(t *testing.T, db string) evidence.Qualification {
	t.Helper()
	q, err := ops.ImportQualification(t.Context(), db, f.lock, f.result)
	require.NoError(t, err)
	return q
}

func openQualifiedStore(t *testing.T, db string) *evidence.Store {
	t.Helper()
	store, err := evidence.Open(db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestVerifiedControlRejectsFalseClaimsAndDrift(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "target.db")
	f := newControl(t, dir, "whisper-medium", 20)
	for k, v := range map[string]any{"scope": "formal_acceptance", "decision": "reject", "critical_defects": 1, "accepted": 3,
		"version": "fake", "condition": "gpu", "promoted": true, "comparisons": 3, "requires_review": 1, "route_id": "whisper-small"} {
		original := f.report[k]
		f.report[k] = v
		bad := f.write(t, filepath.Join(dir, "tampered"), f.report)
		_, err := ops.ImportQualification(t.Context(), db, f.lock, bad["path"])
		require.Error(t, err, "unchecked field %s", k)
		f.report[k] = original
	}
	_, err := os.Stat(db)
	require.ErrorIs(t, err, os.ErrNotExist, "failed validation must not modify the destination")
	q := f.importInto(t, db)
	require.Equal(t, q, f.importInto(t, db))
	store := openQualifiedStore(t, db)
	choose := func() evidence.Choice {
		c, err := evidence.Select(t.Context(), store, evidence.DefaultRule(), evidence.ChoiceRequest{Job: evidence.JobDictate, Platform: evidenceHostPlatform(), Condition: "cpu"})
		require.NoError(t, err)
		return c
	}
	good := choose()
	require.False(t, good.Degraded, good.Reason)
	require.Equal(t, 21.0, good.Candidates[0].Values["cold_latency_p95_ms"])
	require.Equal(t, 23.0, good.Candidates[0].Values["warm_latency_p95_ms"])
	require.Equal(t, int64(4), good.Candidates[0].Counts.Positive)
	bad := newControl(t, t.TempDir(), "whisper-base", 10)
	_, err = ops.ImportQualification(t.Context(), db, bad.lock, bad.result)
	require.ErrorContains(t, err, "unmatched")
	require.Len(t, choose().Candidates, 1)
	_, err = store.DB().Exec("UPDATE evidence_takes SET created_at='2000-01-01T00:00:00Z'")
	require.NoError(t, err)
	require.Contains(t, choose().Reason, "stale_qualification_measurement")
	_, err = store.DB().Exec("UPDATE evidence_takes SET created_at=?", evidence.Now())
	require.NoError(t, err)
	require.Contains(t, choose().Reason, "stale_qualification_evidence")
}

func TestQualificationRequiresUnconditionedRawCapture(t *testing.T) {
	for mode, change := range map[string]func(map[string]any){
		"unidentified": func(m map[string]any) { m["unidentified_speakers"] = true },
		"denoise":      func(m map[string]any) { m["policy_details"].(map[string]string)["ingress_denoise"] = "true" },
		"prompt":       func(m map[string]any) { m["initial_prompt"] = "override" },
	} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			db := filepath.Join(dir, "target.db")
			f := newControl(t, dir, "whisper-small", 20, change)
			_, err := ops.ImportQualification(t.Context(), db, f.lock, f.result)
			require.ErrorContains(t, err, "unqualified")
			require.NoFileExists(t, db)
		})
	}
}
