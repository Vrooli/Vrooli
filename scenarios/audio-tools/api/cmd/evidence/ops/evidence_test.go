package ops

import (
	. "audio-tools/internal/evidence"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"audio-tools/internal/recordingjobs"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func writeFixture(t *testing.T, dir, name string, samples []float64) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, WAVFromSamples(samples, 16000), 0o600))
	return path
}

func dictateRecord(t *testing.T, dir, route, condition, producerID, hypothesis string, latency float64, observed string) ProducerRecord {
	t.Helper()
	return ProducerRecord{
		Producer: "stt.transcribe", RecordID: producerID, Job: JobDictate,
		CaseKey: "dictation-fox", RouteID: route, Platform: "linux/amd64", Condition: condition,
		LatencyMs: latency, AudioPath: writeFixture(t, dir, route+"-"+condition+"-"+producerID+".wav", goodToneSamples(1500, 220, 0)),
		ReferenceText:  "the quick brown fox jumps over the lazy dog",
		HypothesisText: hypothesis,
		ObservedAt:     observed,
	}
}

func TestStoreIngestsProducersAndSelectionUsesOneStore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "evidence.db"))
	require.NoError(t, err)
	defer store.Close()
	sensors := DefaultSensors()
	rule := DefaultRule()
	observed := "2026-12-21T10:00:00Z"

	exact := "the quick brown fox jumps over the lazy dog"
	oneEdit := "the quick brown fox jumps over a lazy dog"
	a, err := IngestProducerRecord(ctx, store, sensors, dictateRecord(t, dir, "whisper-small", "gpu", "job-a", exact, 150, observed))
	require.NoError(t, err)
	require.True(t, a.Passed)
	b, err := IngestProducerRecord(ctx, store, sensors, dictateRecord(t, dir, "whisper-medium", "gpu", "job-b", oneEdit, 80, observed))
	require.NoError(t, err)
	require.False(t, b.Passed, "a single substitution misses the dictation accuracy floor but still stores readings for ranking")
	require.NotEmpty(t, b.Readings)
	c, err := IngestProducerRecord(ctx, store, sensors, dictateRecord(t, dir, "whisper-base", "gpu", "job-c", exact, 300, observed))
	require.NoError(t, err)
	require.True(t, c.Passed)

	// Re-ingesting the same producer record is idempotent across the store.
	again, err := IngestProducerRecord(ctx, store, sensors, dictateRecord(t, dir, "whisper-small", "gpu", "job-a", exact, 150, observed))
	require.NoError(t, err)
	require.Equal(t, a.TakeID, again.TakeID)

	choice, err := Select(ctx, store, rule, ChoiceRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "gpu"})
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.Contains(t, choice.Reason, "insufficient_positive_cases")
	require.Equal(t, "whisper-small", choice.RouteID)

	// Removing a route's readings demotes it with no code or rule change.
	removed, err := store.DeleteRouteReadings(ctx, JobDictate, "whisper-small")
	require.NoError(t, err)
	require.Greater(t, removed, int64(0))
	choice, err = Select(ctx, store, rule, ChoiceRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "gpu"})
	require.NoError(t, err)
	require.True(t, choice.Degraded, "other single takes cannot qualify")
	for _, candidate := range choice.Candidates {
		if candidate.RouteID == "whisper-small" {
			require.False(t, candidate.Eligible)
			require.Contains(t, candidate.RejectionReasons, "unmeasured:no_readings")
		}
	}

	// Restoring readings keeps the original take identity and the diagnostic scope.
	_, err = IngestProducerRecord(ctx, store, sensors, dictateRecord(t, dir, "whisper-small", "gpu", "job-a", exact, 150, observed))
	require.NoError(t, err)

	// The operator's blind-pair pick cannot admit an unqualified candidate.
	pick, err := store.RecordPick(ctx, OperatorPick{
		Job: JobDictate, WinnerTakeID: b.TakeID, LoserTakeID: a.TakeID, Operator: "operator", Note: "blind pair",
	})
	require.NoError(t, err)
	require.Equal(t, "whisper-medium", pick.WinnerRouteID)
	choice, err = Select(ctx, store, rule, ChoiceRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "gpu"})
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.NotEqual(t, "whisper-medium", choice.RouteID)

	snap, err := ExportAll(store, ctx)
	require.NoError(t, err)
	require.Equal(t, 1, snap.Counts["cases"])
	require.Equal(t, 3, snap.Counts["takes"])
	require.Greater(t, snap.Counts["readings"], 10)
	require.Equal(t, 1, snap.Counts["operator_picks"])
	require.Len(t, snap.Picks, 1)
	require.Len(t, snap.Takes, 3)

	explain, err := ExplainChoice(ctx, store, rule, ChoiceRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "gpu"})
	require.NoError(t, err)
	require.Contains(t, explain.Summary, rule.ID)
	require.Contains(t, explain.Summary, RuleSHA256()[:12])
	require.Contains(t, explain.Summary, "whisper-medium")
	require.NotEmpty(t, explain.Evidence)
	joined, _ := json.Marshal(explain)
	require.Contains(t, string(joined), b.TakeID)
	require.Contains(t, string(joined), "operator_net_wins=0", "votes on unqualified takes cannot affect ranking")
	require.Contains(t, string(joined), "wer=")
}

func TestNoSilentDefaultDegradesRecordsFallbackAndExplains(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "evidence.db"))
	require.NoError(t, err)
	defer store.Close()
	rule := DefaultRule()
	sensors := DefaultSensors()

	// A fresh cell has no measurement: it must degrade, never quietly default.
	choice, err := Select(ctx, store, rule, ChoiceRequest{
		Job: JobDictate, Platform: "linux/amd64", Condition: "gpu", WriteFallback: true,
	})
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.True(t, choice.Fallback)
	require.Equal(t, "whisper-small", choice.RouteID)
	require.Contains(t, choice.Reason, "no measured route satisfied")
	require.Contains(t, choice.Reason, "degraded fallback route")

	fallbacks, err := store.ListFallbacks(ctx, JobDictate)
	require.NoError(t, err)
	require.Len(t, fallbacks, 1)
	require.Equal(t, "selection", fallbacks[0].Source)
	require.Equal(t, "whisper-small", fallbacks[0].FallbackRouteID)
	require.Equal(t, choice.Reason, fallbacks[0].Cause)

	// A measured route with damaged audio also fails the defect floor, so it
	// cannot become the default; the reply is degraded and explains why.
	silence := make([]float64, 16000)
	damaged := dictateRecord(t, dir, "whisper-base", "cpu", "damaged-job", "the quick brown fox jumps over the lazy dog", 90, "2026-12-21T11:00:00Z")
	damaged.AudioPath = writeFixture(t, dir, "damaged.wav", silence)
	_, err = IngestProducerRecord(ctx, store, sensors, damaged)
	require.NoError(t, err)
	choice, err = Select(ctx, store, rule, ChoiceRequest{
		Job: JobDictate, Platform: "linux/amd64", Condition: "cpu", WriteFallback: true,
	})
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.NotEqual(t, "whisper-base", choice.RouteID)
	require.Contains(t, choice.Reason, "defect_floor_failed")
	explain, err := ExplainChoice(ctx, store, rule, ChoiceRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "cpu"})
	require.NoError(t, err)
	require.Contains(t, explain.Summary, "DEGRADED fallback")
	require.Contains(t, explain.Evidence[0], "rejected")
}

func TestProducerFallbacksAndRecordingJobReachEvidenceStore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "evidence.db"))
	require.NoError(t, err)
	defer store.Close()
	sensors := DefaultSensors()

	// Producer stt_recording_jobs record: a decoded TranscribeResponse proto.
	audioPath := writeFixture(t, dir, "producer-job.wav", goodToneSamples(1500, 220, 0))
	result, err := proto.Marshal(&sttv1.TranscribeResponse{
		Text: "the quick brown fox jumps over the lazy dog", ModelId: "whisper-small",
		ProviderId: "whisper-stt", ProviderTier: commonv1.ProviderTier_PROVIDER_TIER_UNSPECIFIED, LatencyMs: 123,
	})
	require.NoError(t, err)
	job := recordingjobs.Job{
		ID: "record-job-1", ModelID: "whisper-small", Result: result, Status: recordingjobs.Completed,
		CreatedAt: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 21, 9, 1, 0, 0, time.UTC),
	}
	rec, err := ProducerFromRecordingJob(job, audioPath, "the quick brown fox jumps over the lazy dog", "linux/amd64", "gpu")
	require.NoError(t, err)
	require.Equal(t, "stt.recording_job", rec.Producer)
	ingested, err := IngestProducerRecord(ctx, store, sensors, rec)
	require.NoError(t, err)
	require.True(t, ingested.Passed)
	require.Equal(t, "whisper-small", ingested.RouteID)

	// Producer usage_rows fallback record from a TTS/STT handler fallback.
	usagePath := filepath.Join(dir, "usage.db")
	usageDB, err := sql.Open("sqlite", usagePath)
	require.NoError(t, err)
	defer usageDB.Close()
	_, err = usageDB.Exec(`CREATE TABLE usage_rows (
		operation_id TEXT PRIMARY KEY, emitted_at TEXT NOT NULL, capability TEXT NOT NULL,
		operation TEXT NOT NULL, provider_tier TEXT NOT NULL, provider_id TEXT NOT NULL,
		model_id TEXT NOT NULL DEFAULT '', latency_ms REAL NOT NULL, credits_charged INTEGER NOT NULL DEFAULT 0,
		prompt_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
		audio_duration_seconds REAL NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '',
		fallback_reason TEXT NOT NULL DEFAULT '', user_identity TEXT NOT NULL DEFAULT '')`)
	require.NoError(t, err)
	_, err = usageDB.Exec(`INSERT INTO usage_rows(operation_id, emitted_at, capability, operation, provider_tier,
		provider_id, model_id, latency_ms, fallback_reason) VALUES
		('op-fallback-1', '2026-12-21T09:02:00Z', 'stt', 'transcribe', 'local', 'whisper-local',
		 'whisper-small', 250, 'byok_to_local:upstream_timeout')`)
	require.NoError(t, err)
	recorded, err := IngestUsageFallbacks(ctx, store, usageDB)
	require.NoError(t, err)
	require.Len(t, recorded, 1)
	require.Equal(t, JobDictate, recorded[0].Job)
	require.Equal(t, "usage_rows", recorded[0].Source)
	require.Equal(t, "op-fallback-1", recorded[0].SourceRef)
	require.Equal(t, "byok_to_local:upstream_timeout", recorded[0].Cause)
	require.Equal(t, "byok", recorded[0].RequestedRouteID)
	require.Equal(t, "whisper-local", recorded[0].FallbackRouteID)
	all, err := store.ListFallbacks(ctx, "")
	require.NoError(t, err)
	require.Len(t, all, 1)
}

func TestCanaryOnDriftChangesTableOrRecordsWhyNot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "evidence.db"))
	require.NoError(t, err)
	defer store.Close()
	sensors := DefaultSensors()
	rule := DefaultRule()

	exact := "the quick brown fox jumps over the lazy dog"
	oneEdit := "the quick brown fox jumps over a lazy dog"
	threeEdits := "the quick red fox leaps over a lazy cat"
	for _, rec := range []ProducerRecord{
		dictateRecord(t, dir, "whisper-small", "gpu", "base-a", exact, 100, "2026-12-21T12:00:00Z"),
		dictateRecord(t, dir, "whisper-medium", "gpu", "base-b", oneEdit, 50, "2026-12-21T12:00:00Z"),
	} {
		_, err := IngestProducerRecord(ctx, store, sensors, rec)
		require.NoError(t, err)
	}
	baseline, err := RunCanary(ctx, store, sensors, rule, CanaryRequest{
		Job: JobDictate, Platform: "linux/amd64", DeviceClass: "gpu",
	})
	require.NoError(t, err)
	require.Equal(t, "baseline", baseline.Status)
	require.False(t, baseline.Changed)

	// Fresh canary measurements on the new device cannot qualify a route.
	cpuProbe := []ProducerRecord{
		dictateRecord(t, dir, "whisper-small", "cpu", "cpu-a", threeEdits, 120, "2026-12-21T12:05:00Z"),
		dictateRecord(t, dir, "whisper-medium", "cpu", "cpu-b", exact, 90, "2026-12-21T12:05:00Z"),
	}
	probePath := filepath.Join(dir, "cpu-probe.json")
	raw, err := json.Marshal(cpuProbe)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(probePath, raw, 0o600))
	drift, err := RunCanary(ctx, store, sensors, rule, CanaryRequest{
		Job: JobDictate, Platform: "linux/amd64", DeviceClass: "cpu", Probe: NewFileCanaryProbe(probePath),
	})
	require.NoError(t, err)
	require.Equal(t, "reran", drift.Status)
	require.False(t, drift.Changed)
	require.Contains(t, drift.Reason, "gpu->cpu")
	require.Contains(t, drift.Reason, "missing_qualification")
	after := drift.Table["after"].(map[string]any)
	require.Equal(t, "whisper-small", after["route_id"])
	require.Equal(t, true, after["degraded"])

	// Drift cpu -> gpu where the same route remains first records why it did not change.
	gpuProbe := []ProducerRecord{
		dictateRecord(t, dir, "whisper-small", "gpu", "gpu2-a", oneEdit, 100, "2026-12-21T12:10:00Z"),
		dictateRecord(t, dir, "whisper-medium", "gpu", "gpu2-b", exact, 50, "2026-12-21T12:10:00Z"),
	}
	require.NoError(t, os.WriteFile(probePath, mustJSON(t, gpuProbe), 0o600))
	unchanged, err := RunCanary(ctx, store, sensors, rule, CanaryRequest{
		Job: JobDictate, Platform: "linux/amd64", DeviceClass: "gpu", Probe: NewFileCanaryProbe(probePath),
	})
	require.NoError(t, err)
	require.Equal(t, "reran", unchanged.Status)
	require.False(t, unchanged.Changed)
	require.Contains(t, unchanged.Reason, "unchanged")
	require.Contains(t, unchanged.Reason, "because")
	after = unchanged.Table["after"].(map[string]any)
	require.Equal(t, "whisper-small", after["route_id"])
	require.Equal(t, true, after["degraded"])

	noDrift, err := RunCanary(ctx, store, sensors, rule, CanaryRequest{
		Job: JobDictate, Platform: "linux/amd64", DeviceClass: "gpu",
	})
	require.NoError(t, err)
	require.Equal(t, "no-drift", noDrift.Status)
	require.False(t, noDrift.Changed)

	runs, err := store.ListCanaryRuns(ctx, JobDictate, "linux/amd64")
	require.NoError(t, err)
	require.Len(t, runs, 4)
}

func TestRouteProfilesAndRouteRemovalHaveNoCodePath(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "evidence.db"))
	require.NoError(t, err)
	defer store.Close()
	for _, phase := range []string{"cold", "warm", "peak"} {
		require.NoError(t, store.UpsertRouteProfile(ctx, RouteProfile{
			RouteID: "whisper-small", Platform: "linux/amd64", Condition: "gpu", Phase: phase,
			LatencyMs: map[string]float64{"cold": 900, "warm": 140, "peak": 410}[phase],
			MemoryMB:  640, DiskMB: 480, CostMicros: 0, Source: "host measurement",
		}))
	}
	profiles, err := store.ListRouteProfiles(ctx)
	require.NoError(t, err)
	require.Len(t, profiles, 3)
	require.Equal(t, "cold", profiles[0].Phase)
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

func goodToneSamples(durationMs int, baseHz, phase float64) []float64 {
	sr := 16000
	n := sr * durationMs / 1000
	out := make([]float64, n)
	for i := range out {
		t := float64(i) / float64(sr)
		out[i] = 0.22*math.Sin(2*math.Pi*baseHz*t+phase) +
			0.10*math.Sin(2*math.Pi*(baseHz*2)*t+phase) +
			0.05*math.Sin(2*math.Pi*(baseHz*3)*t+phase)
	}
	return out
}

func TestSinglePerfectTakeCannotOutrankCompleteDictationCohort(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "matched.db"))
	require.NoError(t, err)
	defer store.Close()
	for i, key := range []string{"fox", "fox", "second"} {
		route := "whisper-small"
		text := "the quick brown fox jumps over a lazy dog"
		if i == 0 {
			route = "whisper-medium"
			text = "the quick brown fox jumps over the lazy dog"
		}
		rec := dictateRecord(t, dir, route, "gpu", route+key, text, 100, "")
		rec.CaseKey = key
		_, err = IngestProducerRecord(ctx, store, DefaultSensors(), rec)
		require.NoError(t, err)
	}
	choice, err := Select(ctx, store, DefaultRule(), ChoiceRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "gpu"})
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.Equal(t, "whisper-small", choice.RouteID)
	require.Contains(t, choice.Candidates[0].RejectionReasons, "incomplete_cohort:1/2")
}

func TestDictationCorpusAndNoTarget(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "controls.db"))
	require.NoError(t, err)
	defer store.Close()
	cfg := DefaultSensors()
	for i, ref := range []string{"one", "two", "three four five six seven eight nine ten", ""} {
		rec := dictateRecord(t, dir, "whisper-small", "cpu", ref+"case", ref, 100, "2026-12-26T00:00:00Z")
		rec.CaseKey = rec.RecordID
		rec.ReferenceText = ref
		if i == 2 {
			rec.HypothesisText = "three four five six seven eight"
		}
		if i == 3 {
			rec.AudioPath = writeFixture(t, dir, "silence.wav", make([]float64, 16000))
			rec.NoTarget = true
			_, err = IngestProducerRecord(ctx, store, cfg, rec)
			require.ErrorContains(t, err, "completed attempt")
			rec.Completed = true
		}
		got, err := IngestProducerRecord(ctx, store, cfg, rec)
		require.NoError(t, err)
		if rec.NoTarget {
			require.True(t, got.Passed)
		}
	}
	req := ChoiceRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "cpu"}
	choice, err := Select(ctx, store, DefaultRule(), req)
	require.NoError(t, err)
	require.True(t, choice.Degraded, "incomplete diagnostic cohort must not qualify")
	require.Equal(t, &DictationCounts{Words: 10, Edits: 2, Positive: 3, Exact: 2, Controls: 1}, choice.Candidates[0].Counts)
	require.Equal(t, 0.2, choice.Candidates[0].Values["wer"])
	require.Equal(t, 0.666667, choice.Candidates[0].Values["zero_edit_rate"])
	bad := dictateRecord(t, dir, "whisper-small", "cpu", "bad", "...", 100, "2026-12-26T00:01:00Z")
	bad.ReferenceText = ""
	bad.CaseKey = "case"
	bad.NoTarget = true
	bad.Completed = true
	got, err := IngestProducerRecord(ctx, store, cfg, bad)
	require.NoError(t, err)
	require.False(t, got.Passed)
	choice, err = Select(ctx, store, DefaultRule(), req)
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.Contains(t, choice.Reason, "false_insertion")
}

func TestRepeatedLiveFallbacksCountAndExplicitEventReplaysDeduplicate(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "evidence.db"))
	require.NoError(t, err)
	defer store.Close()
	router := NewRouter(store, DefaultRule())
	match := MatchRequest{Job: JobDictate, Platform: "linux/amd64", Condition: "gpu"}
	for range 2 {
		_, err := Select(ctx, store, router.Rule, ChoiceRequest{Job: match.Job, Platform: match.Platform, Condition: match.Condition, WriteFallback: true})
		require.NoError(t, err)
		_, err = router.RecordUnservable(ctx, match, "original", "replacement", "offline")
		require.NoError(t, err)
		_, err = store.RecordFallback(ctx, Fallback{Job: match.Job, Source: "import", SourceRef: "op-1", Cause: "offline"})
		require.NoError(t, err)
	}
	events, err := store.ListFallbacks(ctx, match.Job)
	require.NoError(t, err)
	counts := map[string]int{}
	for _, event := range events {
		require.NotEmpty(t, event.SourceRef)
		counts[event.Source]++
	}
	require.Equal(t, map[string]int{"import": 1, "selection": 2, "selection_route_unservable": 2}, counts)
}

func TestCanaryRequiresAtomicMeasurementsBeforeAdvancingBaseline(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "evidence.db"))
	require.NoError(t, err)
	defer store.Close()
	req := CanaryRequest{Job: JobDictate, Platform: "linux/amd64", DeviceClass: "gpu"}
	run := func() (CanaryRun, error) { return RunCanary(ctx, store, DefaultSensors(), DefaultRule(), req) }
	_, err = run()
	require.NoError(t, err)
	req.DeviceClass = "cpu"
	good := dictateRecord(t, dir, "whisper-small", "cpu", "cpu-1", "the quick brown fox jumps over the lazy dog", 100, "2026-12-21T12:00:00Z")
	bad := good
	bad.Condition = "gpu"
	broken := good
	broken.RecordID = ""
	path := filepath.Join(dir, "probe.json")
	for _, rows := range [][]ProducerRecord{nil, {}, {good, bad}, {good, broken}} {
		if rows != nil {
			require.NoError(t, os.WriteFile(path, mustJSON(t, rows), 0600))
			req.Probe = NewFileCanaryProbe(path)
		}
		failed, err := run()
		require.Error(t, err)
		require.Equal(t, "error", failed.Status)
		require.Equal(t, "gpu", failed.PreviousCondition)
		takes, err := store.ListTakes(ctx, JobDictate, req.Platform, "")
		require.NoError(t, err)
		require.Empty(t, takes)
	}
	require.NoError(t, os.WriteFile(path, mustJSON(t, []ProducerRecord{good}), 0600))
	measured, err := run()
	require.NoError(t, err)
	require.Equal(t, "reran", measured.Status)
	require.Equal(t, "gpu", measured.PreviousCondition)
}
