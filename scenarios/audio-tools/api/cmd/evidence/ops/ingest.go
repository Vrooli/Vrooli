package ops

import (
	. "audio-tools/internal/evidence"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"

	"audio-tools/internal/recordingjobs"

	"google.golang.org/protobuf/proto"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// ProducerRecord is the common export shape for a producer's own result
// record: an STT transcription job, TTS synthesis, clone match or a
// conversation turn record.
type ProducerRecord struct {
	Completed         bool                `json:"completed,omitempty"`
	NoTarget          bool                `json:"no_target,omitempty"`
	Producer          string              `json:"producer"`
	RecordID          string              `json:"record_id"`
	Job               Job                 `json:"job"`
	CaseKey           string              `json:"case_key"`
	RouteID           string              `json:"route_id"`
	Platform          string              `json:"platform"`
	Condition         string              `json:"condition"`
	AcousticCondition string              `json:"acoustic_condition,omitempty"`
	Fingerprint       string              `json:"fingerprint"`
	LatencyMs         float64             `json:"latency_ms"`
	AudioSHA256       string              `json:"audio_sha256,omitempty"`
	AudioPath         string              `json:"audio_path"`
	TargetAudioPath   string              `json:"target_audio_path,omitempty"`
	ReferenceText     string              `json:"reference_text,omitempty"`
	HypothesisText    string              `json:"hypothesis_text,omitempty"`
	Conversation      *ConversationRecord `json:"conversation,omitempty"`
	Metadata          map[string]any      `json:"metadata,omitempty"`
	ObservedAt        string              `json:"observed_at,omitempty"`
}

// IngestResult reports the stored case, take and readings.
type IngestResult struct {
	CaseID    string         `json:"case_id"`
	TakeID    string         `json:"take_id"`
	Job       Job            `json:"job"`
	RouteID   string         `json:"route_id"`
	Platform  string         `json:"platform"`
	Condition string         `json:"condition"`
	Readings  []Reading      `json:"readings"`
	Passed    bool           `json:"passed"`
	Details   map[string]any `json:"details,omitempty"`
}

// ReadProducerFile decodes one producer export JSON file.
func ReadProducerFile(path string) (ProducerRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ProducerRecord{}, err
	}
	var rec ProducerRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return ProducerRecord{}, fmt.Errorf("parse producer record: %w", err)
	}
	return rec, nil
}

// EvaluateProducerRecord applies the same completion and sensor rules for
// read-only evaluation and ingestion, before writing any case or take.
func EvaluateProducerRecord(sensors SensorConfig, rec ProducerRecord) (EvaluateResult, error) {
	return evaluateProducerRecord(sensors, &rec)
}

func evaluateProducerRecord(sensors SensorConfig, rec *ProducerRecord) (EvaluateResult, error) {
	if rec.Producer == replayProducer && !rec.Completed {
		return EvaluateResult{}, errors.New("cannot evaluate a failed stream replay")
	}
	if rec.NoTarget && !rec.Completed {
		return EvaluateResult{}, errors.New("no_target requires a completed attempt, including when no words were returned")
	}
	audio, err := os.ReadFile(rec.AudioPath)
	if err != nil {
		return EvaluateResult{}, fmt.Errorf("read take audio: %w", err)
	}
	if len(audio) == 0 {
		return EvaluateResult{}, errors.New("empty take audio")
	}
	audioHash := fmt.Sprintf("%x", sha256.Sum256(audio))
	if rec.AudioSHA256 != "" && audioHash != rec.AudioSHA256 {
		return EvaluateResult{}, errors.New("take audio digest mismatch")
	}
	rec.AudioSHA256 = audioHash
	var target []byte
	if rec.TargetAudioPath != "" {
		target, err = os.ReadFile(rec.TargetAudioPath)
		if err != nil {
			return EvaluateResult{}, fmt.Errorf("read clone target audio: %w", err)
		}
	}
	return EvaluateTake(sensors, EvaluateInput{
		Job: rec.Job, NoTarget: rec.NoTarget, AudioWAV: audio, TargetWAV: target,
		ReferenceText: rec.ReferenceText, HypothesisText: rec.HypothesisText,
		LatencyMs: rec.LatencyMs, Conversation: rec.Conversation,
	})
}

// IngestProducerRecord stores one producer result record as a frozen case,
// a take, and the sensors' readings. Re-ingesting the same producer_ref is
// idempotent and refreshes only that take's readings.
func IngestProducerRecord(ctx context.Context, store *Store, sensors SensorConfig, rec ProducerRecord) (IngestResult, error) {
	if store == nil {
		return IngestResult{}, errors.New("ingest requires an evidence store")
	}
	var result IngestResult
	err := store.Record(ctx, func(batch Recorder) error {
		var err error
		result, err = ingestProducer(ctx, batch, sensors, rec)
		return err
	})
	return result, err
}

// IngestProducers streams an entire cohort in a single write transaction.
func IngestProducers(ctx context.Context, store *Store, sensors SensorConfig, input io.Reader) (int, error) {
	decoder := json.NewDecoder(input)
	count := 0
	err := store.Record(ctx, func(batch Recorder) error {
		for {
			var rec ProducerRecord
			err := decoder.Decode(&rec)
			if err == io.EOF && count > 0 {
				return nil
			}
			if err == nil {
				_, err = ingestProducer(ctx, batch, sensors, rec)
			}
			if err != nil {
				return fmt.Errorf("producer %d: %w", count+1, err)
			}
			count++
		}
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

func ingestProducer(ctx context.Context, store Recorder, sensors SensorConfig, rec ProducerRecord) (IngestResult, error) {
	if rec.Producer == "" || rec.RecordID == "" {
		return IngestResult{}, errors.New("producer record requires producer and record_id")
	}
	if rec.CaseKey == "" {
		return IngestResult{}, errors.New("producer record requires case_key")
	}
	if rec.RouteID == "" {
		return IngestResult{}, errors.New("producer record requires route_id")
	}
	if rec.AudioPath == "" {
		return IngestResult{}, errors.New("producer record requires audio_path for defect floors")
	}
	if rec.Platform == "" {
		rec.Platform = "linux/amd64"
	}
	if rec.Condition == "" {
		rec.Condition = "unknown"
	}
	evaluated, err := evaluateProducerRecord(sensors, &rec)
	if err != nil {
		return IngestResult{}, fmt.Errorf("evaluate take sensors: %w", err)
	}
	// Bind readings to their original payload. Retrying an identity with
	// different text, audio or metadata must never rewrite the earlier take.
	raw, err := json.Marshal(rec)
	if err != nil {
		return IngestResult{}, err
	}
	payload := fmt.Sprintf("%x", sha256.Sum256(raw))
	metadata := map[string]any{}
	maps.Copy(metadata, rec.Metadata)
	metadata["producer_sha256"] = payload
	metadata["completed"] = rec.Completed
	metadata["audio_sha256"] = rec.AudioSHA256
	c, err := store.UpsertCase(ctx, Case{
		Job: rec.Job, CaseKey: rec.CaseKey, SourceRef: rec.Producer + ":" + rec.RecordID, Frozen: true,
	})
	if err != nil {
		return IngestResult{}, err
	}
	producerRef := rec.Producer + ":" + rec.RecordID
	take, err := store.InsertTake(ctx, Take{
		CaseID: c.ID, Job: rec.Job, RouteID: rec.RouteID, Platform: rec.Platform, Condition: rec.Condition,
		Fingerprint: rec.Fingerprint, ProducerRef: producerRef, LatencyMs: rec.LatencyMs,
		AudioPath: rec.AudioPath, Metadata: metadata, CreatedAt: rec.ObservedAt,
		ID: "take-" + stableID(producerRef),
	})
	if err != nil {
		return IngestResult{}, err
	}
	if take.Metadata["producer_sha256"] != payload {
		return IngestResult{}, errors.New("producer identity already has a different or legacy payload, use a new record_id")
	}
	for i := range evaluated.Readings {
		evaluated.Readings[i].TakeID = take.ID
		evaluated.Readings[i].ObservedAt = take.CreatedAt
	}
	if err := store.ReplaceReadings(ctx, take.ID, evaluated.Readings); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{
		CaseID: c.ID, TakeID: take.ID, Job: take.Job, RouteID: take.RouteID,
		Platform: take.Platform, Condition: take.Condition, Readings: evaluated.Readings,
		Passed: evaluated.Passed, Details: evaluated.Details,
	}, nil
}

// ProducerFromRecordingJob adapts the existing stt_recording_jobs producer
// record (a decrypted recordingjobs.Job holding a proto TranscribeResponse)
// into the common producer record shape.
func ProducerFromRecordingJob(job recordingjobs.Job, audioPath, referenceText, platform, condition string) (ProducerRecord, error) {
	if job.Status != recordingjobs.Completed {
		return ProducerRecord{}, fmt.Errorf("recording job %q is %s, not completed", job.ID, job.Status)
	}
	if len(job.Result) == 0 {
		return ProducerRecord{}, fmt.Errorf("recording job %q has no result", job.ID)
	}
	var result sttv1.TranscribeResponse
	if err := proto.Unmarshal(job.Result, &result); err != nil {
		return ProducerRecord{}, fmt.Errorf("decode recording job result: %w", err)
	}
	routeID := result.GetModelId()
	if routeID == "" {
		routeID = job.ModelID
	}
	return ProducerRecord{
		Completed: true, Producer: "stt.recording_job", RecordID: job.ID, Job: JobDictate,
		CaseKey: "recording-job/" + job.ID, RouteID: routeID, Platform: platform, Condition: condition,
		Fingerprint: "", LatencyMs: result.GetLatencyMs(), AudioPath: audioPath,
		ReferenceText: referenceText, HypothesisText: result.GetText(),
		Metadata: map[string]any{
			"model_id": job.ModelID, "provider_id": result.GetProviderId(),
			"provider_tier": result.GetProviderTier().String(), "filtered": result.GetFiltered(),
			"job_status": string(job.Status),
		},
		ObservedAt: job.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
	}, nil
}

// IngestUsageFallbacks copies every producer-recorded fallback from the
// existing usage_rows table into the evidence store. STT/TTS handlers already
// write fallback_reason when a higher tier fails and a lower tier serves.
func IngestUsageFallbacks(ctx context.Context, store *Store, usageDB *sql.DB) ([]Fallback, error) {
	if store == nil || usageDB == nil {
		return nil, errors.New("usage fallback ingest requires evidence store and usage database")
	}
	rows, err := usageDB.QueryContext(ctx, `SELECT operation_id, emitted_at, capability, operation, provider_tier,
		provider_id, model_id, fallback_reason FROM usage_rows WHERE fallback_reason <> '' ORDER BY emitted_at, operation_id`)
	if err != nil {
		return nil, fmt.Errorf("read usage_rows fallback records: %w", err)
	}
	defer rows.Close()
	var recorded []Fallback
	for rows.Next() {
		var opID, emitted, capability, operation, tier, providerID, modelID, reason string
		if err := rows.Scan(&opID, &emitted, &capability, &operation, &tier, &providerID, &modelID, &reason); err != nil {
			return nil, err
		}
		job := JobDictate
		if capability == "tts" {
			job = JobSpeak
		} else if capability != "stt" && capability != "" {
			job = Job(capability)
		}
		requested := parseRequestedTier(reason)
		fallbackRoute := providerID
		if fallbackRoute == "" {
			fallbackRoute = tier
		}
		recordedOne, err := store.RecordFallback(ctx, Fallback{
			Job: job, Platform: "linux/amd64", Condition: tier,
			RequestedRouteID: requested, FallbackRouteID: fallbackRoute,
			Cause: reason, Source: "usage_rows", SourceRef: opID, CreatedAt: emitted,
		})
		if err != nil {
			return nil, err
		}
		recorded = append(recorded, recordedOne)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return recorded, nil
}

func parseRequestedTier(reason string) string {
	for i := 0; i+4 <= len(reason); i++ {
		if reason[i:i+4] == "_to_" {
			return reason[:i]
		}
	}
	if idx := indexByte(reason, ':'); idx > 0 {
		return reason[:idx]
	}
	return ""
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}
