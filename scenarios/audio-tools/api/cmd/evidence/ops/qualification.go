package ops

import (
	"audio-tools/internal/catalog"
	"audio-tools/internal/evidence"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// ImportQualification is the only positive transition from a software
// comparison into the automatic selector. A diagnostic keep alone has no effect.
func ImportQualification(ctx context.Context, target, lockPath, resultPath string) (evidence.Qualification, error) {
	var q evidence.Qualification
	raw, err := os.ReadFile(resultPath)
	if err != nil {
		return q, err
	}
	var r controlResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return q, err
	}
	q = evidence.Qualification{Scope: r.Scope, RouteID: r.Route, Version: r.Version, Platform: r.Platform, Condition: r.Condition, Comparisons: r.Comparisons,
		ResultSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), CohortSHA256: r.Frozen.SHA256}
	if err = r.verifyControl(ctx, lockPath, &q); err != nil {
		return q, err
	}
	base, ok := catalog.DefaultModels().ByID(q.BaseModel)
	if !ok || base.Runtime != "whisper.cpp" || base.Capability != catalog.CapabilitySTT || !base.DefaultEligible() || q.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		return q, errors.New("qualification requires a local catalog model on the measured platform")
	}
	db, err := r.openSnapshot()
	if err != nil {
		return q, err
	}
	defer db.Close()
	if hash, err := digestFile(r.DB.Path); err != nil || hash != r.DB.SHA256 {
		return q, errors.New("locked source changed during verification")
	}
	store, err := r.destination(target)
	if err != nil {
		return q, err
	}
	defer store.Close()
	return store.InstallQualification(ctx, db, q)
}

// Compare the actual capture, materialized output, serving recipe and every
// sensor against immutable inputs. No inferred device or synthetic transcript.
func (set *captureSet) verifyCapture(ctx context.Context, db *sql.DB, c controlCase, frozen FrozenCase, q *evidence.Qualification) (string, error) {
	var metadata, producer, path, observed string
	var latency float64
	if err := db.QueryRowContext(ctx, `SELECT producer_ref,metadata_json,latency_ms,audio_path,created_at FROM evidence_takes WHERE id=?`, c.Take).Scan(&producer, &metadata, &latency, &path, &observed); err != nil {
		return "", err
	}
	meta := unmarshalJSONObject(metadata)
	phase, _ := meta["phase"].(string)
	if !strings.HasPrefix(producer, "stt.transcribe:") || meta["completed"] != true || meta["reference_text"] != c.Reference || c.Hypothesis != c.Reference || !c.Accepted || latency <= 0 || (phase != "cold" && phase != "warm") {
		return "", errors.New("incomplete or inexact producer evidence")
	}
	if (meta["origin"] != nil && meta["origin"] != "software_regression") || frozen.NoTarget || frozen.RawSHA256 != "" || frozen.SourceKind != "first_party_control" || path != frozen.AudioPath || frozen.AudioSHA256 == "" || frozen.AudioSHA256 != meta["audio_sha256"] {
		return "", errors.New("unverified regression audio")
	}
	capture, _ := meta["raw_capture"].(string)
	hash := set.pins[filepath.Clean(capture)]
	data, err := os.ReadFile(capture)
	if err != nil || hash == "" || meta["raw_capture_sha256"] != hash || fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
		return "", errors.New("raw capture not pinned")
	}
	var raw struct {
		Text          string
		AudioSHA256   string `json:"audio_sha256"`
		Unidentified  bool   `json:"unidentified_speakers"`
		InitialPrompt string `json:"initial_prompt"`
		ObservedAt    string `json:"observed_at"`
		Tier          string `json:"provider_tier"`
		Completed     *bool
		Error         string
		Filtered      bool
		Model         string            `json:"model_id"`
		Provider      string            `json:"provider_id"`
		Latency       float64           `json:"latency_ms"`
		Policy        map[string]string `json:"policy_details"`
	}
	if json.Unmarshal(data, &raw) != nil || raw.Filtered || (raw.Completed != nil && !*raw.Completed) || raw.Error != "" || raw.AudioSHA256 != frozen.AudioSHA256 || raw.ObservedAt != observed || raw.Tier != "PROVIDER_TIER_LOCAL" {
		return "", errors.New("incomplete or unmatched local capture")
	}
	if raw.Unidentified || raw.InitialPrompt != "" || raw.Policy["ingress_denoise"] != "" && raw.Policy["ingress_denoise"] != "false" {
		return "", errors.New("capture has unqualified speaker, prompt or denoise settings")
	}
	if raw.Text != meta["raw_text"] || raw.Model != q.BaseModel || raw.Provider != "whisper-stt" || raw.Latency != latency ||
		raw.Policy["evidence_platform"] != q.Platform || raw.Policy["evidence_condition"] != q.Condition || raw.Policy["evidence_choice_route"] != "" || raw.Policy["evidence_degraded"] == "true" || raw.Policy["evidence_post_processor_applied"] == "true" {
		return "", errors.New("raw capture, placement or model mismatch")
	}
	if err := verifyPhase(raw.Policy, phase, set.inferences); err != nil {
		return "", err
	}
	mode := raw.Policy["managed_whisper_mode"]
	if mode == "" || (q.Condition == "cpu") != (mode == "cpu") || (q.Mode != "" && q.Mode != mode) {
		return "", errors.New("missing or mixed backend")
	}
	q.Mode = mode
	model := raw.Policy["managed_whisper_selected_model_sha256"]
	worker := raw.Policy["managed_whisper_runtime_sha256"]
	if model == "" || worker == "" || (q.ModelSHA256 != "" && (q.ModelSHA256 != model || q.RuntimeSHA256 != worker)) {
		return "", errors.New("missing or mixed model/runtime identity")
	}
	q.ModelSHA256, q.RuntimeSHA256 = model, worker
	if err := set.verifyWorker(capture, hash, raw.Policy, frozen, latency, q); err != nil {
		return "", err
	}
	if q.ContractSHA256 == "" {
		if raw.Text != c.Hypothesis {
			return "", errors.New("direct model output changed")
		}
	} else if meta["serving_contract_sha256"] != q.ContractSHA256 {
		return "", errors.New("serving contract mismatch")
	}

	measured, err := EvaluateProducerRecord(evidence.DefaultSensors(), ProducerRecord{
		Job: evidence.JobDictate, AudioPath: path, AudioSHA256: frozen.AudioSHA256, LatencyMs: latency, ReferenceText: c.Reference, HypothesisText: c.Hypothesis,
	})
	if err != nil || !measured.Passed {
		return "", errors.New("sensor replay failed")
	}
	rows, err := db.QueryContext(ctx, `SELECT sensor_id,metric,value,passed,kind,detail_json FROM evidence_readings WHERE take_id=?`, c.Take)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	expected := map[string]evidence.Reading{}
	for _, r := range measured.Readings {
		expected[r.Metric] = r
	}
	for rows.Next() {
		var sensor, metric, kind, detail string
		var value float64
		var passed bool
		if err := rows.Scan(&sensor, &metric, &value, &passed, &kind, &detail); err != nil {
			return "", err
		}
		r, ok := expected[metric]
		raw, _ := json.Marshal(r.Detail)
		if !ok || r.SensorID != sensor || value != r.Value || !passed || kind != r.Kind || detail != string(raw) {
			return "", fmt.Errorf("sensor replay differs for %s", metric)
		}
		delete(expected, metric)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(expected) != 0 {
		return "", errors.New("incomplete sensor evidence")
	}
	return phase, nil
}

// The latency sample belongs to the worker's actual inference sequence.
// A readiness probe can consume sequence 1. Never relabel that worker cold.
func verifyPhase(policy map[string]string, phase string, seen map[string]bool) error {
	generation := policy["managed_whisper_generation"]
	if b, err := hex.DecodeString(generation); err != nil || len(b) != sha256.Size {
		return errors.New("missing worker generation")
	}
	n, err := strconv.ParseUint(policy["managed_whisper_sequence"], 10, 64)
	if err != nil || n == 0 || (n == 1) != (phase == "cold") || (phase != "cold" && phase != "warm") {
		return errors.New("inference sequence disagrees with measurement phase")
	}
	key := fmt.Sprintf("%s/%d", generation, n)
	if seen[key] {
		return errors.New("duplicate worker inference")
	}
	seen[key] = true
	return nil
}
