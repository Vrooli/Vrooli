package experiment

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

type fakeJobs struct {
	jobs map[string]modelvariant.JobRecord
}

func (f fakeJobs) Create(context.Context, modelvariant.JobRecord) error { return nil }
func (f fakeJobs) Get(_ context.Context, id string) (modelvariant.JobRecord, error) {
	record, ok := f.jobs[id]
	if !ok {
		return modelvariant.JobRecord{}, fmt.Errorf("job %s not found", id)
	}
	return record, nil
}
func (f fakeJobs) List(context.Context) ([]modelvariant.JobRecord, error) { return nil, nil }
func (f fakeJobs) Transition(context.Context, string, modelvariant.State, modelvariant.State, string, string, string, time.Time) (modelvariant.JobRecord, error) {
	return modelvariant.JobRecord{}, nil
}
func (f fakeJobs) SetResult(context.Context, string, modelvariant.JobResult, time.Time) (modelvariant.JobRecord, error) {
	return modelvariant.JobRecord{}, nil
}

func TestCreateAttachCompareAndRank(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	passJob := testJob(t, "exp-compare", "arm-lora", "job-pass", "pass_rate", 0.5, 0.8, true)
	failJob := testJob(t, "exp-compare", "arm-base", "job-fail", "pass_rate", 0.5, 0.5, false)
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.Now = func() time.Time { return now }
	manifest, err := store.Create(context.Background(), passJob, "", "compare recipes", nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if manifest.ID != "exp-compare" || len(manifest.Arms) != 1 {
		t.Fatalf("manifest = %+v", manifest)
	}
	if _, err := store.AddArm(context.Background(), manifest.ID, failJob); err != nil {
		t.Fatalf("AddArm: %v", err)
	}
	jobs := fakeJobs{jobs: map[string]modelvariant.JobRecord{"job-pass": passJob, "job-fail": failJob}}
	comparison, err := store.Compare(context.Background(), manifest.ID, jobs, now)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if comparison.Winner != "job-pass" {
		t.Fatalf("winner = %q, comparison = %+v", comparison.Winner, comparison)
	}
	if len(comparison.Ranking) != 1 || comparison.Ranking[0] != "job-pass" {
		t.Fatalf("ranking = %+v", comparison.Ranking)
	}
	if comparison.Digest == "" {
		t.Fatal("comparison has no digest")
	}
	again, err := store.Compare(context.Background(), manifest.ID, jobs, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if again.Digest != comparison.Digest {
		t.Fatalf("comparison digest changed with time: %s vs %s", comparison.Digest, again.Digest)
	}
	path, err := store.SaveComparison(context.Background(), comparison)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, "exp-compare.comparison.json") {
		t.Fatalf("comparison path = %s", path)
	}
}

func TestComparePrefersLowerSlopRate(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	good := testJob(t, "exp-slop", "arm-a", "job-a", "slop_rate", 0.4, 0.10, true)
	better := testJob(t, "exp-slop", "arm-b", "job-b", "slop_rate", 0.4, 0.05, true)
	store, _ := NewStore(t.TempDir())
	store.Now = func() time.Time { return now }
	if _, err := store.Create(context.Background(), good, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddArm(context.Background(), "exp-slop", better); err != nil {
		t.Fatal(err)
	}
	jobs := fakeJobs{jobs: map[string]modelvariant.JobRecord{"job-a": good, "job-b": better}}
	comparison, err := store.Compare(context.Background(), "exp-slop", jobs, now)
	if err != nil {
		t.Fatal(err)
	}
	if !comparison.LowerIsBetter || comparison.Winner != "job-b" {
		t.Fatalf("comparison = %+v", comparison)
	}
}

func TestAddArmRejectsUncomparableJobs(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	base := testJob(t, "exp-strict", "arm-a", "job-a", "pass_rate", 0.5, 0.8, true)
	store, _ := NewStore(t.TempDir())
	store.Now = func() time.Time { return now }
	if _, err := store.Create(context.Background(), base, "", "", nil); err != nil {
		t.Fatal(err)
	}
	otherExperiment := testJob(t, "exp-other", "arm-b", "job-b", "pass_rate", 0.5, 0.8, true)
	if _, err := store.AddArm(context.Background(), "exp-strict", otherExperiment); err == nil || !strings.Contains(err.Error(), "belongs to experiment") {
		t.Fatalf("error = %v, want experiment mismatch", err)
	}
	otherSuite := testJob(t, "exp-strict", "arm-c", "job-c", "pass_rate", 0.5, 0.8, true)
	otherSuite.Plan.Evaluation.SuiteID = "different-suite"
	if _, err := store.AddArm(context.Background(), "exp-strict", otherSuite); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("error = %v, want suite mismatch", err)
	}
	otherBase := testJob(t, "exp-strict", "arm-d", "job-d", "pass_rate", 0.5, 0.8, true)
	otherBase.Plan.Base.Files[0].SHA256 = strings.Repeat("9", 64)
	otherBase.Plan.Steps[0].InputSHA256[0] = strings.Repeat("9", 64)
	if _, err := store.AddArm(context.Background(), "exp-strict", otherBase); err == nil || !strings.Contains(err.Error(), "base digest") {
		t.Fatalf("error = %v, want base mismatch", err)
	}
}

func testJob(t *testing.T, experimentID, armID, jobID, primary string, baseValue, candidateValue float64, qualified bool) modelvariant.JobRecord {
	t.Helper()
	dir := t.TempDir()
	rights := modelvariant.RightsPin{
		Ref: filepath.Join(dir, "rights.json"), SHA256: strings.Repeat("b", 64),
		License: "Apache-2.0", Classification: "unrestricted",
		Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
	base := modelvariant.ArtifactPin{
		ModelID: "base-model", Source: "https://example.invalid/base", Revision: strings.Repeat("a", 40),
		Format: "safetensors",
		Files:  []modelvariant.FilePin{{Path: filepath.Join(dir, "base.safetensors"), SHA256: strings.Repeat("1", 64), Bytes: 100}},
		Rights: rights,
	}
	dataset := modelvariant.DatasetManifest{
		Schema: modelvariant.DatasetSchema, ID: "dataset", Revision: strings.Repeat("c", 40), CreatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		Source: "fixture", License: "Apache-2.0", Rights: rights,
		Splits: map[string]modelvariant.Split{
			"train": {Files: []modelvariant.FilePin{{Path: filepath.Join(dir, "train.jsonl"), SHA256: strings.Repeat("2", 64), Bytes: 10}}},
		},
		Scrub:      modelvariant.ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "test"},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	catalog := testCatalog(primary)
	plan, err := modelvariant.BuildPlan(modelvariant.BuildInput{
		JobID: jobID, ExperimentID: experimentID, ArmID: armID, Role: "code.local",
		RecipeID: "test-lora", Catalog: catalog, Base: base, Dataset: &dataset, DatasetSplit: "train",
		Evaluation: modelvariant.EvaluationPin{
			SuiteID: "suite", SuiteRevision: strings.Repeat("d", 40), CaseManifestSHA: strings.Repeat("e", 64),
			Split: "heldout", GraderRevision: strings.Repeat("f", 40), PrimaryMetric: primary, MinDelta: 0.01,
		},
		Output: modelvariant.ArtifactTarget{Path: filepath.Join(dir, "out", "adapter.safetensors"), Format: "safetensors", Kind: "adapter"},
		Capacity: modelvariant.Capacity{
			RAMPeakBytes: 1 << 30, VRAMPeakBytes: 1 << 30,
			DiskPaths: []modelvariant.DiskPath{{Path: dir, Role: "work", PeakBytes: 1 << 20}},
		},
		Rights: rights, BaseRights: rights, Now: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	state := modelvariant.StateEvaluated
	events := []modelvariant.Event{
		{At: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), To: modelvariant.StatePlanned, Reason: "plan-created"},
		{At: time.Date(2026, 12, 4, 0, 1, 0, 0, time.UTC), From: modelvariant.StatePlanned, To: modelvariant.StateAdmitted, Reason: "admitted"},
		{At: time.Date(2026, 12, 4, 0, 2, 0, 0, time.UTC), From: modelvariant.StateAdmitted, To: modelvariant.StateRunning, Reason: "started"},
		{At: time.Date(2026, 12, 4, 0, 3, 0, 0, time.UTC), From: modelvariant.StateRunning, To: modelvariant.StateExported, Reason: "exported"},
		{At: time.Date(2026, 12, 4, 0, 4, 0, 0, time.UTC), From: modelvariant.StateExported, To: modelvariant.StateEvaluated, Reason: "evaluated"},
	}
	if qualified {
		state = modelvariant.StateQualified
		events = append(events, modelvariant.Event{At: time.Date(2026, 12, 4, 0, 5, 0, 0, time.UTC), From: modelvariant.StateEvaluated, To: modelvariant.StateQualified, Reason: "gate passed"})
	}
	candidateDigest := strings.Repeat("3", 64)
	evaluation := modelvariant.EvaluationResult{
		Schema: modelvariant.EvaluationSchema, JobID: jobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: plan.Evaluation.Split, GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: plan.PrimaryInputSHA(), CandidateDigest: candidateDigest,
		BaseMetrics:      map[string]float64{primary: baseValue},
		CandidateMetrics: map[string]float64{primary: candidateValue},
		Decision:         "pass", RecordedAt: time.Date(2026, 12, 4, 0, 4, 0, 0, time.UTC),
	}
	artifact := modelvariant.ArtifactPin{
		ModelID: "candidate-" + jobID, Source: "model-forge://test", Revision: strings.Repeat("4", 40),
		Format: "safetensors",
		Files:  []modelvariant.FilePin{{Path: filepath.Join(dir, "out", "adapter.safetensors"), SHA256: candidateDigest, Bytes: 10}},
		Rights: rights,
	}
	return modelvariant.JobRecord{
		Schema: modelvariant.Schema, JobID: jobID, PlanSHA256: plan.PlanSHA256, State: state,
		Attempt: 1, CreatedAt: events[0].At, UpdatedAt: events[len(events)-1].At,
		Plan: plan, Events: events,
		Result: &modelvariant.JobResult{Status: "evaluated", Artifact: &artifact, Evaluation: &evaluation, RecordedAt: time.Date(2026, 12, 4, 0, 4, 0, 0, time.UTC)},
	}
}

func testCatalog(primary string) modelvariant.Catalog {
	provenance := modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"}
	return modelvariant.Catalog{Schema: modelvariant.CatalogSchema, Recipes: map[string]modelvariant.Recipe{
		"test-lora": {
			ID: "test-lora", DisplayName: "Test LoRA", Kind: modelvariant.KindLoRASFT, Engine: "peft-sft",
			Description: "Experiment fixture recipe.",
			Inputs:      modelvariant.RecipeInputs{BaseFormats: []string{"safetensors"}, RequiresDataset: true, RequiresGPU: true},
			Parameters: modelvariant.RecipeParameters{
				Rank: 8, Alpha: 16, Dropout: 0.05, Epochs: 1, LearningRate: 0.0002,
				BatchSize: 1, GradientAccumulation: 1, MaxSeqLen: 128, TargetModules: []string{"q_proj"},
			},
			Outputs:      modelvariant.RecipeOutputs{Kind: "adapter", Format: "safetensors", Serving: []string{"ollama"}},
			Requirements: modelvariant.RecipeRequirements{Tools: []string{"peft-trainer"}},
			Evaluation:   modelvariant.RecipeEvaluation{Required: true, PrimaryMetric: primary, MinDelta: 0.01},
			Rights:       modelvariant.RecipeRights{Redistribution: "allowed-with-obligations"},
			Provenance:   provenance,
		},
	}}
}

func TestSpeechComparisonRequiresRecordedCohorts(t *testing.T) {
	ctx := context.Background()
	const cohort = "word_error_rate.whisper"
	original := testJob(t, "exp-speech", "arm-a", "job-a", "word_error_rate", .6, .45, true)
	original.Plan.Evaluation.Guardrails = map[string]float64{cohort: 0}
	original.Plan.PlanSHA256, _ = modelvariant.PlanDigest(original.Plan)
	original.Result.Evaluation.BaseMetrics[cohort] = .3
	original.Result.Evaluation.CandidateMetrics[cohort] = .29
	store, _ := NewStore(t.TempDir())
	if _, err := store.Create(ctx, original, "", "", nil); err != nil {
		t.Fatal(err)
	}
	shortcut := testJob(t, "exp-speech", "arm-b", "job-b", "word_error_rate", .6, .1, true)
	if _, err := store.AddArm(ctx, "exp-speech", shortcut); err == nil || !strings.Contains(err.Error(), cohort) {
		t.Fatalf("missing cohort should prevent attachment: %v", err)
	}
	// Recheck persisted arms when ranking, including those attached before the guard.
	stale := original
	stale.Plan.Evaluation.Guardrails = nil
	stale.Plan.PlanSHA256, _ = modelvariant.PlanDigest(stale.Plan)
	for _, job := range []modelvariant.JobRecord{original, stale} {
		comparison, err := store.Compare(ctx, "exp-speech", fakeJobs{jobs: map[string]modelvariant.JobRecord{"job-a": job}}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if (comparison.Winner == "job-a") != (job.Plan.Evaluation.Guardrails != nil) {
			t.Fatalf("unexpected cohort eligibility: %+v", comparison)
		}
	}
}
