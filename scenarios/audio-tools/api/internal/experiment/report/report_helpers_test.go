//go:build audio_lab

package report

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"audio-tools/internal/ai/sttchain"
	sttmocks "audio-tools/internal/ai/sttchain/mocks"
	intcorpus "audio-tools/internal/corpus"
	localdb "audio-tools/internal/database"
	inteval "audio-tools/internal/eval"
	"audio-tools/internal/experiment/evaldeps"
	exprecipe "audio-tools/internal/experiment/recipe"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/testutil/mocks"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"

	apidb "github.com/vrooli/api-core/database"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

func experimentCorpus(t *testing.T) *intcorpus.Service {
	t.Helper()
	database := db.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(intcorpus.Schema)); err != nil {
		t.Fatalf("apply corpus schema: %v", err)
	}
	clk := scheduletest.New(time.Date(2026, 7, 23, 0, 0, 0, 0, time.UTC))
	return intcorpus.NewService(intcorpus.NewSQLiteRepository(database, clk), mocks.NewFakeBlobStore(), clk)
}

func TestRunExperimentReport_DefaultRecipeExecutesCorpusThroughProvider(t *testing.T) {
	ctx := context.Background()
	corpus := experimentCorpus(t)
	clip, err := corpus.CreateClip(ctx, intcorpus.CreateClipInput{
		Audio: []byte{0, 0, 0, 0}, ReferenceText: "expected", DurationMs: 1,
		SampleRateHz: 16_000, Format: "pcm_s16le", Source: intcorpus.SourceScripted,
	})
	if err != nil {
		t.Fatalf("create clip: %v", err)
	}
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	report, realized, err := RunExperimentReport(ctx, evaldeps.New(nil, corpus, func(string) sttchain.Provider { return provider }, sttpkg.Defaults(), nil, "", nil), corpus, nil, nil, &experimentv1.ExperimentRecipe{
		ClipIds: []string{clip.ID}, ChunkMs: 100,
		Strategies: []*evalv1.EvalStrategy{{Kind: "batch"}},
	}, nil)
	if err != nil {
		t.Fatalf("run experiment report: %v", err)
	}
	if realized["phase"] != "default" || len(report.PerStrategy) != 1 || report.PerStrategy[0].WER != 0 {
		t.Fatalf("unexpected report=%#v realized=%#v", report, realized)
	}
	if denoise, ok := realized["denoise"].(map[string]any); !ok || denoise["enabled"] != false {
		t.Fatalf("report should persist explicit denoise identity: %#v", realized["denoise"])
	}
	foundIdentity := false
	for _, warning := range report.Warnings {
		foundIdentity = foundIdentity || warning.Code == "denoise_configuration" && strings.Contains(warning.Message, "disabled")
	}
	if !foundIdentity {
		t.Fatalf("report should expose denoise setting in its identity: %#v", report.Warnings)
	}
}

func TestRunExperimentReportRejectsUnavailableDenoiser(t *testing.T) {
	_, _, err := RunExperimentReport(context.Background(), inteval.RunnerDeps{}, nil, nil, nil, &experimentv1.ExperimentRecipe{DenoiseEnabled: true}, nil)
	if err == nil || !strings.Contains(err.Error(), "FFmpeg is required") {
		t.Fatalf("denoise request should fail when FFmpeg is unavailable, got %v", err)
	}
}

func TestRunExperimentReport_LongFormMaterializesAndEvaluates(t *testing.T) {
	ctx := context.Background()
	corpus := experimentCorpus(t)
	clip, err := corpus.CreateClip(ctx, intcorpus.CreateClipInput{
		Audio: make([]byte, exprecipe.CanonicalSampleRate*2), ReferenceText: "expected", DurationMs: 1_000,
		SampleRateHz: exprecipe.CanonicalSampleRate, Format: "pcm_s16le", Source: intcorpus.SourceScripted,
		TimedReference: &intcorpus.TimedReference{
			Words:      []intcorpus.TimedWord{{Word: "expected", StartSeconds: .1, EndSeconds: .5}},
			Provenance: intcorpus.TimingProvenance{Status: "human_reviewed", SourceReference: "fixture", Reviewer: "reviewer", ReviewMethod: "listen", ReviewedAt: "2026-11-20T12:00:00Z"},
		},
	})
	if err != nil {
		t.Fatalf("create clip: %v", err)
	}
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	recipe := &experimentv1.ExperimentRecipe{
		ClipIds: []string{clip.ID}, ChunkMs: 100, Seed: 7,
		Strategies: []*evalv1.EvalStrategy{{Kind: "batch"}},
		LongForm:   &experimentv1.LongFormRecipe{Enabled: true, TargetDurationSeconds: 1},
	}
	report, realized, err := RunExperimentReport(ctx, evaldeps.New(nil, corpus, func(string) sttchain.Provider { return provider }, sttpkg.Defaults(), nil, "", nil), corpus, nil, nil, recipe, nil)
	if err != nil {
		t.Fatalf("run long-form report: %v", err)
	}
	if realized["phase"] != "long_form" || !realized["long_form"].(bool) || recipe.RealizedDurationMs == 0 || len(recipe.RealizedClipIds) == 0 {
		t.Fatalf("long-form realization = %#v recipe=%#v", realized, recipe)
	}
	if len(report.PerStrategy) != 1 || report.PerStrategy[0].WER != 0 || len(report.PerStrategy[0].PerClip) != 1 {
		t.Fatalf("long-form report = %#v", report)
	}
	measured := report.PerStrategy[0].PerClip[0]
	if !measured.TimestampReference.ReviewReady() || measured.TimestampDriftSkipReason != "hypothesis_word_timestamps_absent" {
		t.Fatalf("long-form report should retain the reviewed reference without inventing provider timing: %+v", measured)
	}
}

func TestRunExperimentReport_AugmentationEvaluatesEveryCondition(t *testing.T) {
	ctx := context.Background()
	corpus := experimentCorpus(t)
	clip, err := corpus.CreateClip(ctx, intcorpus.CreateClipInput{
		Audio: make([]byte, exprecipe.CanonicalSampleRate*2), ReferenceText: "expected", DurationMs: 1_000,
		SampleRateHz: exprecipe.CanonicalSampleRate, Format: "pcm_s16le", Source: intcorpus.SourceScripted,
	})
	if err != nil {
		t.Fatalf("create clip: %v", err)
	}
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	recipe := &experimentv1.ExperimentRecipe{
		ClipIds: []string{clip.ID}, ChunkMs: 100, Seed: 7,
		Strategies:   []*evalv1.EvalStrategy{{Kind: "batch"}},
		Augmentation: &experimentv1.AugmentationRecipe{NoiseTypes: []string{"white"}, SnrDb: []float64{12}, InputGainDb: []float64{-20}, CrossNoiseWithInputGain: true},
	}
	report, realized, err := RunExperimentReport(ctx, evaldeps.New(nil, corpus, func(string) sttchain.Provider { return provider }, sttpkg.Defaults(), nil, "", nil), corpus, nil, nil, recipe, nil)
	if err != nil {
		t.Fatalf("run augmented report: %v", err)
	}
	augmentation, ok := realized["augmentation"].(map[string]any)
	if !ok || augmentation["condition_count"] != 4 || augmentation["cross_noise_with_input_gain"] != true || len(recipe.RealizedAugmentationConditions) != 4 {
		t.Fatalf("augmentation realization = %#v recipe=%#v", realized, recipe.RealizedAugmentationConditions)
	}
	if len(report.PerStrategy) != 4 {
		t.Fatalf("augmented report rows = %#v", report.PerStrategy)
	}
	var crossedRow bool
	for _, row := range report.PerStrategy {
		crossedRow = crossedRow || row.ConditionGroup == "noise:white/12db/input_gain:-20db"
	}
	if !crossedRow {
		t.Fatalf("report does not retain crossed noise/gain identity: %#v", report.PerStrategy)
	}
	if report.Summary.WinnerStrategy != string(sttchain.StrategyBuffered)+"/clean" {
		t.Fatalf("augmented report winner %q does not identify the clean condition row", report.Summary.WinnerStrategy)
	}
}

func TestRunExperimentReport_ProviderCellsEvaluateEveryAugmentationCondition(t *testing.T) {
	ctx := context.Background()
	corpus := experimentCorpus(t)
	clip, err := corpus.CreateClip(ctx, intcorpus.CreateClipInput{
		Audio: make([]byte, exprecipe.CanonicalSampleRate*2), ReferenceText: "expected", DurationMs: 1_000,
		SampleRateHz: exprecipe.CanonicalSampleRate, Format: "pcm_s16le", Source: intcorpus.SourceScripted,
	})
	if err != nil {
		t.Fatalf("create clip: %v", err)
	}
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{
		Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyBuffered},
	})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	deps := evaldeps.New(nil, corpus, func(engineID string) sttchain.Provider {
		if engineID == "test-engine" {
			return provider
		}
		return nil
	}, sttpkg.Defaults(), nil, "", nil)
	recipe := &experimentv1.ExperimentRecipe{
		ClipIds: []string{clip.ID}, ChunkMs: 100, Seed: 7,
		Cells:        []*experimentv1.EvaluationCell{{EngineId: "test-engine", Strategy: "batch", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1}},
		Augmentation: &experimentv1.AugmentationRecipe{NoiseTypes: []string{"white"}, SnrDb: []float64{12}},
	}
	report, realized, err := RunExperimentReport(ctx, deps, corpus, nil, nil, recipe, nil)
	if err != nil {
		t.Fatalf("run provider-cell augmented report: %v", err)
	}
	if got := realized["augmentation"].(map[string]any)["condition_count"]; got != 2 {
		t.Fatalf("augmentation condition count = %v, want clean plus noisy", got)
	}
	if len(report.PerStrategy) != 2 {
		t.Fatalf("provider-cell condition rows = %d, want 2", len(report.PerStrategy))
	}
	for _, row := range report.PerStrategy {
		if row.EngineID != "test-engine" || row.BaseStrategy != "buffered_fallback" || row.ConditionGroup == "" || row.WER != 0 {
			t.Fatalf("provider-cell condition row lost identity or measurements: %+v", row)
		}
	}
}

func TestRunProviderCellConditionReports_SkipsSpeakerStagesForBatchCells(t *testing.T) {
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{
		Batch: true, Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyBuffered, sttchain.StrategyVADSegment},
	})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	cells := []*experimentv1.EvaluationCell{
		{EngineId: "batch-engine", Strategy: "batch", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1},
		{EngineId: "stream-engine", Strategy: "vad_segment", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1},
	}
	deps := evaldeps.New(nil, nil, func(engineID string) sttchain.Provider {
		if engineID == "batch-engine" || engineID == "stream-engine" {
			return provider
		}
		return nil
	}, sttpkg.Defaults(), nil, "", nil)
	clips := []inteval.Clip{{ID: "clip-1", PCM: []byte{0, 0, 0, 0}, Format: "pcm_s16le", Reference: "expected", SampleRate: 16_000}}
	conditions := []speakerEvalCondition{
		{ID: "speaker_off"},
		{ID: "extract_on", ExtractionEnabled: true},
	}

	report, err := runProviderCellConditionReports(context.Background(), deps, clips, nil, cells, 100, inteval.EvalOptions{}, conditions, nil)
	if err != nil {
		t.Fatalf("run provider-cell speaker conditions: %v", err)
	}
	if len(report.PerStrategy) != 3 {
		t.Fatalf("strategy rows = %d, want two speaker-off rows and one supported speaker-on row", len(report.PerStrategy))
	}
	var batchSpeakerOn, streamSpeakerOn bool
	for _, row := range report.PerStrategy {
		if row.BaseStrategy == "" {
			t.Fatalf("row lost canonical base strategy identity: %+v", row)
		}
		if row.ExtractionEnabled && row.BaseStrategy == "batch" {
			batchSpeakerOn = true
		}
		if row.ExtractionEnabled && row.BaseStrategy == "vad_segment" {
			streamSpeakerOn = true
			if row.Strategy != "stream-engine/vad_segment/deterministic/extract_on" || row.BaseStrategy != "vad_segment" {
				t.Fatalf("speaker condition identity = strategy %q base %q, want full cell identity plus canonical base strategy", row.Strategy, row.BaseStrategy)
			}
		}
	}
	if batchSpeakerOn {
		t.Fatal("batch cell was reported with speaker extraction enabled even though its executor bypasses speaker stages")
	}
	if !streamSpeakerOn {
		t.Fatal("supported streaming cell did not retain its enabled speaker condition")
	}
	var bypassWarning *inteval.ReportWarning
	for i := range report.Warnings {
		if report.Warnings[i].Code == "speaker_stages_bypassed" {
			bypassWarning = &report.Warnings[i]
			break
		}
	}
	if bypassWarning == nil || !strings.Contains(bypassWarning.Message, "batch-engine:batch") {
		t.Fatalf("batch speaker bypass warning missing: %#v", report.Warnings)
	}
}

func TestRunSpeakerConditionReportsRetainsEarlySkippedWarning(t *testing.T) {
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	deps := evaldeps.New(nil, nil, func(string) sttchain.Provider { return provider }, sttpkg.Defaults(), nil, "", nil)
	conditions := []speakerEvalCondition{{ID: "missing_resource", Skipped: true}, {ID: "baseline"}}
	clips := []inteval.Clip{{ID: "clip", PCM: make([]byte, 3200), SampleRate: 16000, Reference: "expected"}}
	strategies := []*evalv1.EvalStrategy{{Kind: "batch"}}
	report, err := runSpeakerConditionReportsWithOptions(context.Background(), deps, clips, strategies, 0, 100, inteval.EvalOptions{}, conditions, "", nil)
	if err != nil {
		t.Fatalf("evaluate speaker conditions: %v", err)
	}
	if len(report.Warnings) == 0 || report.Warnings[0].Code != "speaker_condition_skipped" {
		t.Fatalf("early skipped condition missing from warnings: %#v", report.Warnings)
	}
}

func TestRunExperimentReport_SpeakerResourceAbsenceIsAnExplicitSkippedReport(t *testing.T) {
	ctx := context.Background()
	corpus := experimentCorpus(t)
	clip, err := corpus.CreateClip(ctx, intcorpus.CreateClipInput{
		Audio: make([]byte, exprecipe.CanonicalSampleRate*2), ReferenceText: "expected", DurationMs: 1_000,
		SampleRateHz: exprecipe.CanonicalSampleRate, Format: "pcm_s16le", Source: intcorpus.SourceScripted,
	})
	if err != nil {
		t.Fatalf("create clip: %v", err)
	}
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	recipe := &experimentv1.ExperimentRecipe{
		ClipIds: []string{clip.ID}, ChunkMs: 100,
		Strategies: []*evalv1.EvalStrategy{{Kind: "batch"}},
		Speaker:    &experimentv1.SpeakerExperimentRecipe{TargetProfileId: "profile", ExtractionEnabled: true},
	}
	report, realized, err := RunExperimentReport(ctx, evaldeps.New(nil, corpus, func(string) sttchain.Provider { return provider }, sttpkg.Defaults(), nil, "", nil), corpus, nil, nil, recipe, nil)
	if err != nil {
		t.Fatalf("run speaker degradation report: %v", err)
	}
	if len(report.PerStrategy) != 0 || len(report.Warnings) < 1 || report.Warnings[0].Code != "speaker_condition_skipped" {
		t.Fatalf("speaker degradation report = %#v", report)
	}
	if realized["speaker"].(map[string]any)["enabled"] != true || !recipe.RealizedSpeakerConditions[0].Skipped {
		t.Fatalf("speaker realization = %#v recipe=%#v", realized, recipe.RealizedSpeakerConditions)
	}
}

func TestEstimateClipSecondsRoundsAndSelectsRequestedClips(t *testing.T) {
	ctx := context.Background()
	corpus := experimentCorpus(t)
	first, err := corpus.CreateClip(ctx, intcorpus.CreateClipInput{Audio: make([]byte, 35_200), ReferenceText: "one", SampleRateHz: 16_000, Format: "pcm_s16le", Source: intcorpus.SourceScripted})
	if err != nil {
		t.Fatalf("create first clip: %v", err)
	}
	if _, err := corpus.CreateClip(ctx, intcorpus.CreateClipInput{Audio: make([]byte, 35_200), ReferenceText: "two", SampleRateHz: 16_000, Format: "pcm_s16le", Source: intcorpus.SourceScripted}); err != nil {
		t.Fatalf("create second clip: %v", err)
	}
	estimate := estimateClipSeconds(corpus)
	if got, err := estimate(ctx, nil); err != nil || got != 3 {
		t.Fatalf("all-clip estimate = %d, %v; want 3, nil", got, err)
	}
	if got, err := estimate(ctx, []string{first.ID}); err != nil || got != 2 {
		t.Fatalf("selected estimate = %d, %v; want 2, nil", got, err)
	}
	if _, err := estimate(ctx, []string{"missing"}); err == nil {
		t.Fatal("missing requested clip must return its repository error")
	}
	if estimateClipSeconds(nil) != nil {
		t.Fatal("nil corpus must disable estimation")
	}
}

func TestExperimentProgressAndWorkUnitsCoverDefaults(t *testing.T) {
	if newExperimentProgress(0, func(int, string) {}) != nil {
		t.Fatal("zero-work progress must be disabled")
	}
	var updates []string
	progress := newExperimentProgress(1, func(percent int, message string) {
		updates = append(updates, message)
		if percent != 90 {
			t.Fatalf("progress = %d, want 90", percent)
		}
	})
	opts := progress.options("", inteval.EvalOptions{})
	opts.Progress(inteval.EvalProgress{})
	if len(updates) != 1 || !strings.Contains(updates[0], "condition default eval: strategy strategy 0/0, clip clip 0/0") {
		t.Fatalf("progress message = %v", updates)
	}

	clips := []inteval.Clip{{}, {}}
	conditions := []speakerEvalCondition{{ID: "run"}, {ID: "skip", Skipped: true}}
	if got := evaluatedSpeakerConditionCount(conditions, true); got != 1 {
		t.Fatalf("evaluated speaker condition count = %d, want 1", got)
	}
	if got := experimentWorkUnits(clips, nil, nil, -1, conditions, true); got != 6 {
		t.Fatalf("default work units = %d, want 6", got)
	}
	thresholdGrid := []float64{0.25, 0.75}
	if got := evalWorkUnits(len(clips), nil, 0, thresholdGrid); got != 10 {
		t.Fatalf("default matrix grid work units = %d, want one batch plus two variants for each default VAD strategy (10)", got)
	}
	if got := evalWorkUnits(len(clips), []*evalv1.EvalStrategy{{Kind: "batch"}}, 0, thresholdGrid); got != 2 {
		t.Fatalf("batch-only threshold grid work units = %d, want 2", got)
	}
	if got := experimentWorkUnits(clips, []exprecipe.ConditionGroup{{Clips: clips}}, []*evalv1.EvalStrategy{{}, {}}, 1, conditions, true); got != 8 {
		t.Fatalf("augmented work units = %d, want 8", got)
	}
	if got := experimentWorkUnits(clips, []exprecipe.ConditionGroup{{Clips: clips}}, []*evalv1.EvalStrategy{{Kind: "batch"}, {Kind: "vad_segment"}}, 0, conditions, true, thresholdGrid); got != 6 {
		t.Fatalf("augmented VAD grid work units = %d, want 6", got)
	}
	if got := cellExperimentWorkUnits(clips, []*experimentv1.EvaluationCell{nil, {RepeatCount: 0}, {RepeatCount: 3}}); got != 6 {
		t.Fatalf("cell work units = %d, want 6", got)
	}
	if got := cellExperimentWorkUnits(clips, []*experimentv1.EvaluationCell{{ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_REALTIME, RepeatCount: 1}}); got != 4 {
		t.Fatalf("realtime cell experiment work units = %d, want deterministic quality plus one paced pass (4)", got)
	}
	if got := cellRecipeWorkUnits(2, []*experimentv1.EvaluationCell{{ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_REALTIME, RepeatCount: 1}}); got != 4 {
		t.Fatalf("realtime cell recipe work units = %d, want 4", got)
	}
	if got := cellRecipeWorkUnits(2, []*experimentv1.EvaluationCell{
		{Strategy: "batch", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1},
		{Strategy: "vad_segment", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1},
	}, thresholdGrid); got != 6 {
		t.Fatalf("mixed provider-cell grid work units = %d, want 6", got)
	}
	providerCells := []*experimentv1.EvaluationCell{
		{Strategy: "batch", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1},
		{Strategy: "vad_segment", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1},
	}
	providerConditions := []speakerEvalCondition{{ID: "off"}, {ID: "on", ExtractionEnabled: true}}
	if got := providerCellExperimentWorkUnits(clips, nil, providerCells, providerConditions, true); got != 6 {
		t.Fatalf("provider-cell work units = %d, want 6 after excluding bypassed speaker-on batch runs", got)
	}
	if got := providerCellExperimentWorkUnits(clips, nil, providerCells, providerConditions, true, thresholdGrid); got != 10 {
		t.Fatalf("provider-cell grid work units = %d, want 10 with VAD variant rows and batch speaker-stage bypass", got)
	}
	if got := evalWorkUnits(math.MaxInt, []*evalv1.EvalStrategy{{Kind: "vad_segment"}}, math.MaxInt32, thresholdGrid); got != math.MaxInt64 {
		t.Fatalf("saturated grid work units = %d, want MaxInt64", got)
	}
}

func TestExperimentHelperEdgesAreExplicit(t *testing.T) {
	if got := safetyThreshold(&experimentv1.ExperimentRecipe{}); got != int32(inteval.DefaultDroppedSpanThresholdWords) {
		t.Fatalf("default threshold = %d", got)
	}
	if got := safetyThreshold(&experimentv1.ExperimentRecipe{DroppedSpanThresholdWords: 9}); got != 9 {
		t.Fatalf("configured threshold = %d", got)
	}
	if got := conditionScope("prefix", ""); got != "prefix" {
		t.Fatalf("condition scope = %q", got)
	}
	if got := conditionScope("", "scope"); got != "scope" {
		t.Fatalf("condition scope = %q", got)
	}
	if got := conditionScope("prefix", "scope"); got != "prefix / scope" {
		t.Fatalf("condition scope = %q", got)
	}
	if warning, ok := longFormSourceDurationWarning(nil, nil); ok || warning.Code != "" {
		t.Fatalf("nil long form = %#v, %t", warning, ok)
	}
	if got := sourceDurationMs([]inteval.Clip{{PCM: make([]byte, exprecipe.CanonicalSampleRate*2)}}); got != 1000 {
		t.Fatalf("default-rate source duration = %d, want 1000", got)
	}
	if _, err := synthesizeCanonicalVoice(nil, nil)(context.Background(), "voice", "text"); err == nil {
		t.Fatal("unconfigured synthesis must fail")
	}
}
