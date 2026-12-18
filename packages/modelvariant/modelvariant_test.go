package modelvariant

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testRevision = "0123456789abcdef0123456789abcdef01234567"
	testSuiteRev = "89abcdef0123456789abcdef0123456789abcdef"
	testGrader   = "fedcba9876543210fedcba9876543210fedcba98"
)

func TestBuildPlanIsDeterministicAndValid(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	input := testBuildInput(t, KindLoRASFT, now)
	first, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	second, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan second: %v", err)
	}
	if first.PlanSHA256 != second.PlanSHA256 {
		t.Fatalf("plan digest is not deterministic: %s vs %s", first.PlanSHA256, second.PlanSHA256)
	}
	if len(first.Steps) != 1 || first.Steps[0].Operation != string(KindLoRASFT) {
		t.Fatalf("unexpected steps: %+v", first.Steps)
	}
	if got := first.Rights.Lineage; len(got) < 4 {
		t.Fatalf("lineage did not include base, dataset, recipe, engine: %+v", got)
	}
}

func TestPlanDigestDetectsTamper(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	plan.Role = "code.other"
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("tampered plan was accepted")
	}
}

func TestPlanPinsWorkerRuntime(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	baseline, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	input := testBuildInput(t, KindLoRASFT, now)
	input.WorkerRuntimeSHA256 = strings.Repeat("a", 64)
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan with worker runtime: %v", err)
	}
	if plan.WorkerRuntimeSHA256 != input.WorkerRuntimeSHA256 {
		t.Fatalf("worker runtime = %q", plan.WorkerRuntimeSHA256)
	}
	if plan.PlanSHA256 == baseline.PlanSHA256 {
		t.Fatal("worker runtime did not change the plan digest")
	}
	input.WorkerRuntimeSHA256 = "not-a-digest"
	if _, err := BuildPlan(input); err == nil {
		t.Fatal("invalid worker runtime digest was accepted")
	}
}

func TestPlanRequiresDatasetForTraining(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	input.Dataset = nil
	if _, err := BuildPlan(input); err == nil {
		t.Fatal("training plan without a dataset was accepted")
	}
}

func TestPlanRejectsOutputOutsideDiskPaths(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	input.Capacity.DiskPaths = []DiskPath{{Path: t.TempDir(), Role: "somewhere-else", PeakBytes: 1 << 30}}
	if _, err := BuildPlan(input); err == nil {
		t.Fatal("output outside the admitted disk paths was accepted")
	}
}

func TestDatasetRejectsSplitLeakage(t *testing.T) {
	dir := t.TempDir()
	rights := testRights(t, dir, "dataset-rights.json", "CC-BY-4.0")
	file := testFile(t, dir, "shared.jsonl", "same bytes")
	manifest := DatasetManifest{
		Schema: DatasetSchema, ID: "coding-traces", Revision: testRevision, CreatedAt: time.Now().UTC(),
		Source: "operator-owned traces", License: "CC-BY-4.0", Rights: rights,
		Splits: map[string]Split{
			"train":   {Files: []FilePin{file}},
			"heldout": {Files: []FilePin{file}},
		},
		Scrub:      ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true},
		Provenance: Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	if err := ValidateDataset(manifest); err == nil || !strings.Contains(err.Error(), "identical file digest") {
		t.Fatalf("expected split leakage rejection, got %v", err)
	}
}

func TestDatasetRequiresScrubForTrainSplit(t *testing.T) {
	dir := t.TempDir()
	rights := testRights(t, dir, "dataset-rights.json", "CC-BY-4.0")
	manifest := DatasetManifest{
		Schema: DatasetSchema, ID: "coding-traces", Revision: testRevision, CreatedAt: time.Now().UTC(),
		Source: "operator-owned traces", License: "CC-BY-4.0", Rights: rights,
		Splits:     map[string]Split{"train": {Files: []FilePin{testFile(t, dir, "train.jsonl", "a")}}},
		Scrub:      ScrubPolicy{PIIRemoved: true},
		Provenance: Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	if err := ValidateDataset(manifest); err == nil || !strings.Contains(err.Error(), "pii_removed") {
		t.Fatalf("expected scrub rejection, got %v", err)
	}
}

func TestEngineArgv(t *testing.T) {
	tool := testExecutable(t, "quantize-tool")
	input := testBuildInput(t, KindQuantize, time.Now().UTC())
	input.RecipeID = "quantize-gguf"
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	t.Setenv("MODEL_FORGE_LLAMA_QUANTIZE", tool)
	registry := NewRegistry()
	invocation, err := registry.BuildStep(plan, plan.Steps[0])
	if err != nil {
		t.Fatalf("BuildStep quantize: %v", err)
	}
	if invocation.Executable != tool {
		t.Fatalf("unexpected executable: %s", invocation.Executable)
	}

	env := EngineEnv{
		Getenv: func(key string) string {
			if key == "MODEL_FORGE_LLAMA_QUANTIZE" {
				return tool
			}
			return ""
		},
		LookPath: func(name string) (string, error) {
			if name == tool {
				return tool, nil
			}
			return "", os.ErrNotExist
		},
	}
	result, err := LlamaQuantizeEngine{}.Build(EngineContext{Plan: plan, Recipe: plan.Recipe, Step: plan.Steps[0], OutputPath: plan.Output.Path, WorkDir: filepath.Dir(plan.Output.Path), Env: []string{"MODEL_FORGE_LLAMA_QUANTIZE=" + tool}})
	if err != nil {
		t.Fatalf("quantize build: %v", err)
	}
	if len(result.Args) != 3 || result.Args[2] != "Q4_K_M" {
		t.Fatalf("unexpected quantize argv: %+v", result.Args)
	}
	if !(LlamaQuantizeEngine{}).Probe(env).Ready {
		t.Fatal("quantize probe did not find the pinned tool")
	}
}

func TestAdapterAndAbliterateArgv(t *testing.T) {
	tool := testExecutable(t, "trainer")
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	invocation, err := PEFTSFTEngine{}.Build(EngineContext{Plan: plan, Recipe: plan.Recipe, Step: plan.Steps[0], OutputPath: plan.Output.Path, WorkDir: filepath.Dir(plan.Output.Path), Env: []string{"MODEL_FORGE_PEFT_TRAINER=" + tool}})
	if err != nil {
		t.Fatalf("adapter build: %v", err)
	}
	joined := strings.Join(invocation.Args, " ")
	for _, want := range []string{"--base", "--dataset", "--output", "--rank 16", "--target-modules q_proj,v_proj"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("adapter argv missing %q: %s", want, joined)
		}
	}

	ablit := testBuildInput(t, KindAbliterate, time.Now().UTC())
	ablit.RecipeID = "abliterate-noslop"
	ablitPlan, err := BuildPlan(ablit)
	if err != nil {
		t.Fatalf("BuildPlan abliterate: %v", err)
	}
	heretic, err := HereticEngine{}.Build(EngineContext{Plan: ablitPlan, Recipe: ablitPlan.Recipe, Step: ablitPlan.Steps[0], OutputPath: ablitPlan.Output.Path, WorkDir: filepath.Dir(ablitPlan.Output.Path), Env: []string{"MODEL_FORGE_HERETIC=" + tool}})
	if err != nil {
		t.Fatalf("heretic build: %v", err)
	}
	hereticArgs := strings.Join(heretic.Args, " ")
	for _, want := range []string{"--config noslop", "--score-targets refusal_rate,slop_rate", "--kl-weight", "--strength 1"} {
		if !strings.Contains(hereticArgs, want) {
			t.Fatalf("heretic argv missing %q: %s", want, hereticArgs)
		}
	}

	tuned := testBuildInput(t, KindAbliterate, time.Now().UTC())
	tuned.RecipeID = "abliterate-noslop"
	tuned.Overrides = &RecipeParameters{Strength: 0.5}
	tunedPlan, err := BuildPlan(tuned)
	if err != nil {
		t.Fatalf("BuildPlan tuned abliterate: %v", err)
	}
	tunedHeretic, err := HereticEngine{}.Build(EngineContext{Plan: tunedPlan, Recipe: tunedPlan.Recipe, Step: tunedPlan.Steps[0], OutputPath: tunedPlan.Output.Path, WorkDir: filepath.Dir(tunedPlan.Output.Path), Env: []string{"MODEL_FORGE_HERETIC=" + tool}})
	if err != nil {
		t.Fatalf("tuned heretic build: %v", err)
	}
	if !strings.Contains(strings.Join(tunedHeretic.Args, " "), "--strength 0.5") {
		t.Fatalf("tuned heretic argv did not carry the override: %v", tunedHeretic.Args)
	}
}

func TestMissingToolIsRefused(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	_, err = PEFTSFTEngine{}.Build(EngineContext{Plan: plan, Recipe: plan.Recipe, Step: plan.Steps[0], OutputPath: plan.Output.Path, Env: []string{"MODEL_FORGE_PEFT_TRAINER"}})
	if !errors.Is(err, ErrToolUnavailable) {
		t.Fatalf("expected ErrToolUnavailable, got %v", err)
	}
}

func TestLedgerLifecycleAndConflict(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	record, err := NewRecord(plan, time.Now().UTC())
	if err != nil {
		t.Fatalf("NewRecord: %v", err)
	}
	store, err := NewFileStore(filepath.Join(t.TempDir(), "ledger"))
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	ctx := context.Background()
	if err := store.Create(ctx, record); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.Create(ctx, record); !errors.Is(err, ErrJobExists) {
		t.Fatalf("duplicate create = %v, want ErrJobExists", err)
	}
	steps := []struct {
		from, to State
		reason   string
		ref, sha string
	}{
		{StatePlanned, StateAdmitted, "capacity granted", "", ""},
		{StateAdmitted, StateRunning, "engine started", "", ""},
		{StateRunning, StateInterrupted, "host restarted", "", ""},
		{StateInterrupted, StateAdmitted, "retry admitted", "", ""},
		{StateAdmitted, StateRunning, "retry started", "", ""},
		{StateRunning, StateExported, "artifact exported", "", ""},
		{StateExported, StateEvaluated, "held-out result recorded", "", ""},
		{StateEvaluated, StateQualified, "gate passed", "", ""},
	}
	for _, step := range steps {
		if _, err := store.Transition(ctx, plan.JobID, step.from, step.to, step.reason, step.ref, step.sha, time.Now().UTC()); err != nil {
			t.Fatalf("transition %s -> %s: %v", step.from, step.to, err)
		}
	}
	if _, err := store.Transition(ctx, plan.JobID, StateRunning, StateExported, "stale", "", "", time.Now().UTC()); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale transition = %v, want ErrConflict", err)
	}
	got, err := store.Get(ctx, plan.JobID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.State != StateQualified || len(got.Events) != len(steps)+1 {
		t.Fatalf("unexpected record: state=%s events=%d", got.State, len(got.Events))
	}
	list, err := store.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %d, %v", len(list), err)
	}
}

func TestGate(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	base := plan.PrimaryInputSHA()
	candidate := sha256Hex([]byte("candidate"))
	good := EvaluationResult{
		Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: base, CandidateDigest: candidate,
		BaseMetrics:      map[string]float64{"pass_rate": 0.70, "refusal_rate": 0.10},
		CandidateMetrics: map[string]float64{"pass_rate": 0.78, "refusal_rate": 0.09},
		Decision:         "pass", RecordedAt: time.Now().UTC(),
	}
	decision, err := Gate(good, plan, GatePolicyFor(plan))
	if err != nil || !decision.Pass {
		t.Fatalf("good gate = %+v, %v", decision, err)
	}
	regressed := good
	regressed.CandidateMetrics = map[string]float64{"pass_rate": 0.78, "refusal_rate": 0.20}
	decision, err = Gate(regressed, plan, GatePolicyFor(plan))
	if err != nil || decision.Pass {
		t.Fatalf("regressed gate = %+v, %v", decision, err)
	}
	if _, err := Gate(good, plan, GatePolicy{PrimaryMetric: "pass_rate", MinDelta: 2}); err != nil {
		t.Fatalf("gate with explicit policy: %v", err)
	}
}

func TestEvaluationRejectsSameDigest(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	e := EvaluationResult{
		Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: plan.PrimaryInputSHA(), CandidateDigest: plan.PrimaryInputSHA(),
		BaseMetrics: map[string]float64{"pass_rate": 0.7}, CandidateMetrics: map[string]float64{"pass_rate": 0.8},
		Decision: "pass", RecordedAt: time.Now().UTC(),
	}
	if err := ValidateEvaluation(e); err == nil {
		t.Fatal("evaluation with identical base/candidate digest was accepted")
	}
}

func TestReportContainsFactsAndNoDatasetBody(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	record, err := NewRecord(plan, time.Now().UTC())
	if err != nil {
		t.Fatalf("NewRecord: %v", err)
	}
	var buffer bytes.Buffer
	if err := RenderModelCard(&buffer, record, NewRegistry(), EngineEnv{}); err != nil {
		t.Fatalf("RenderModelCard: %v", err)
	}
	text := buffer.String()
	for _, want := range []string{plan.ExperimentID, plan.Recipe.ID, plan.PlanSHA256, "What this does not prove"} {
		if !strings.Contains(text, want) {
			t.Fatalf("report missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "this is the training row body") {
		t.Fatal("report leaked dataset body")
	}
}

func TestVerifyPlanFiles(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if err := VerifyPlanFiles(plan, true); err != nil {
		t.Fatalf("verify valid plan files: %v", err)
	}
	basePath := plan.Base.Files[0].Path
	original, err := os.ReadFile(basePath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte(nil), original...)
	tampered[0] ^= 0xff
	if err := os.WriteFile(basePath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPlanFiles(plan, true); err == nil {
		t.Fatal("digest tamper was accepted")
	}
	if err := os.WriteFile(basePath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(basePath); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPlanFiles(plan, false); err == nil {
		t.Fatal("missing pinned file was accepted")
	}
}

func TestParametersRejectOutOfBounds(t *testing.T) {
	bad := RecipeParameters{Rank: 0, Alpha: 16, LearningRate: 0.001, TargetModules: []string{"q_proj"}}
	if err := ValidateParameters(KindLoRASFT, bad); err == nil {
		t.Fatal("rank 0 accepted")
	}
	qlora := RecipeParameters{Rank: 8, Alpha: 16, LearningRate: 0.001, TargetModules: []string{"q_proj"}}
	if err := ValidateParameters(KindQLoRASFT, qlora); err == nil {
		t.Fatal("QLoRA without quantization bits accepted")
	}
}

func testBuildInput(t *testing.T, kind RecipeKind, now time.Time) BuildInput {
	t.Helper()
	dir := t.TempDir()
	base := ArtifactPin{
		ModelID: "Qwen/Qwen3-4B-Instruct", Source: "https://huggingface.co/Qwen/Qwen3-4B-Instruct",
		Revision: testRevision, Format: "safetensors",
		Files:  []FilePin{testFile(t, dir, "model.safetensors", "base weights")},
		Rights: testRights(t, dir, "base-rights.json", "Apache-2.0"),
	}
	dataset := testDataset(t, dir)
	output := filepath.Join(dir, "out", "candidate.bin")
	if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		t.Fatal(err)
	}
	capacity := Capacity{
		RAMPeakBytes: 8 << 30, VRAMPeakBytes: 12 << 30, GPURequired: true,
		DiskPaths: []DiskPath{
			{Path: filepath.Join(dir, "out"), Role: "candidate-output", PeakBytes: 2 << 30},
			{Path: filepath.Join(dir, "work"), Role: "checkpoints", PeakBytes: 4 << 30},
		},
	}
	if err := os.MkdirAll(filepath.Join(dir, "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	recipeID := "lora-sft"
	if kind == KindQuantize {
		recipeID = "quantize-gguf"
		base.Format = "gguf"
	}
	if kind == KindAbliterate {
		recipeID = "abliterate-noslop"
	}
	return BuildInput{
		JobID: "job-lora-1", ExperimentID: "exp-workflow-1", ArmID: "arm-lora", Role: "code.local",
		RecipeID: recipeID, Catalog: testCatalog(), Base: base, Dataset: dataset, DatasetSplit: "train",
		Evaluation: EvaluationPin{
			SuiteID: "coding-heldout", SuiteRevision: testSuiteRev, CaseManifestSHA: sha256Hex([]byte("cases")),
			Split: "heldout", GraderRevision: testGrader, PrimaryMetric: "pass_rate", MinDelta: 0.02,
			Guardrails: map[string]float64{"refusal_rate": 0.01},
		},
		Output:   ArtifactTarget{Path: output, Format: "safetensors", Kind: "adapter"},
		Capacity: capacity,
		Rights:   testRights(t, dir, "candidate-rights.json", "Apache-2.0"),
		Now:      now,
	}
}

func testCatalog() Catalog {
	provenance := Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"}
	baseInputs := RecipeInputs{BaseFormats: []string{"safetensors"}}
	outputs := RecipeOutputs{Kind: "adapter", Format: "safetensors", Serving: []string{"ollama", "llama-cpp-server"}}
	return Catalog{Schema: CatalogSchema, Recipes: map[string]Recipe{
		"lora-sft": {
			ID: "lora-sft", DisplayName: "LoRA SFT", Kind: KindLoRASFT, Engine: "peft-sft",
			Description: "Supervised adapter training on a pinned dataset.", Inputs: RecipeInputs{BaseFormats: baseInputs.BaseFormats, RequiresDataset: true, RequiresGPU: true},
			Parameters: RecipeParameters{Rank: 16, Alpha: 32, Dropout: 0.05, Epochs: 2, LearningRate: 0.0002, BatchSize: 4, GradientAccumulation: 4, MaxSeqLen: 2048, TargetModules: []string{"q_proj", "v_proj"}},
			Outputs:    outputs, Requirements: RecipeRequirements{Tools: []string{"peft-trainer"}, MinVRAMGB: 12, MinRAMGB: 16, MinDiskGB: 8},
			Evaluation: RecipeEvaluation{Required: true, PrimaryMetric: "pass_rate", MinDelta: 0.02, Guardrails: map[string]float64{"refusal_rate": 0.01}},
			Rights:     RecipeRights{Redistribution: "allowed-with-obligations", Obligations: []string{"retain the base license"}},
			Provenance: provenance,
		},
		"quantize-gguf": {
			ID: "quantize-gguf", DisplayName: "GGUF quantize", Kind: KindQuantize, Engine: "llama-quantize",
			Description: "Quantize a GGUF base with the managed llama.cpp tool.", Inputs: RecipeInputs{BaseFormats: []string{"gguf"}},
			Parameters: RecipeParameters{Quantization: "Q4_K_M"}, Outputs: RecipeOutputs{Kind: "gguf", Format: "gguf", Serving: []string{"ollama", "llama-cpp-server"}},
			Requirements: RecipeRequirements{Tools: []string{"llama-quantize"}},
			Evaluation:   RecipeEvaluation{Required: true, PrimaryMetric: "pass_rate", MinDelta: 0},
			Rights:       RecipeRights{Redistribution: "allowed-with-obligations"}, Provenance: provenance,
		},
		"abliterate-noslop": {
			ID: "abliterate-noslop", DisplayName: "Abliterate: no slop", Kind: KindAbliterate, Engine: "heretic",
			Description: "Training-free behavior steering against slop, hedging, and sycophancy.", Inputs: RecipeInputs{BaseFormats: []string{"safetensors"}, RequiresGPU: true},
			Parameters:   RecipeParameters{RecipeConfig: "noslop", ScoreTargets: []string{"refusal_rate", "slop_rate"}, KLWeight: 0.1, Strength: 1.0},
			Outputs:      RecipeOutputs{Kind: "full", Format: "safetensors", Serving: []string{"ollama", "llama-cpp-server"}},
			Requirements: RecipeRequirements{Tools: []string{"heretic"}, MinVRAMGB: 12, MinRAMGB: 16, MinDiskGB: 16},
			Evaluation:   RecipeEvaluation{Required: true, PrimaryMetric: "slop_rate", MinDelta: 0.05, Guardrails: map[string]float64{"pass_rate": 0.01}},
			Rights:       RecipeRights{Redistribution: "allowed-with-obligations"}, Provenance: provenance,
		},
	}}
}

func testDataset(t *testing.T, dir string) *DatasetManifest {
	t.Helper()
	train := testFile(t, dir, "train.jsonl", "this is the training row body")
	heldout := testFile(t, dir, "heldout.jsonl", "this is the held-out row body")
	rights := testRights(t, dir, "dataset-rights.json", "CC-BY-4.0")
	return &DatasetManifest{
		Schema: DatasetSchema, ID: "coding-traces", Revision: testRevision, CreatedAt: time.Now().UTC(),
		Source: "operator-owned traces", License: "CC-BY-4.0", Rights: rights,
		Splits: map[string]Split{
			"train":   {Files: []FilePin{train}, Purpose: "adapter training"},
			"heldout": {Files: []FilePin{heldout}, Purpose: "qualification"},
		},
		Scrub:      ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "operator"},
		Provenance: Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
}

func testFile(t *testing.T, dir, name, body string) FilePin {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body))
	return FilePin{Path: path, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}
}

func testRights(t *testing.T, dir, name, license string) RightsPin {
	t.Helper()
	body := []byte(`{"license":"` + license + `","reviewed":"2026-12-04"}`)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return RightsPin{
		Ref: path, SHA256: hex.EncodeToString(sum[:]), License: license, Classification: "unrestricted",
		EvidenceURL: "https://example.invalid/license", Uses: []RightsUse{UseLocalInference},
	}
}

func testExecutable(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGateNonInferiorityTolerance(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	e := EvaluationResult{
		Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: plan.PrimaryInputSHA(), CandidateDigest: sha256Hex([]byte("candidate")),
		BaseMetrics:      map[string]float64{"pass_rate": 0.80},
		CandidateMetrics: map[string]float64{"pass_rate": 0.76},
		Decision:         "pass", RecordedAt: time.Now().UTC(),
	}
	decision, err := Gate(e, plan, GatePolicy{PrimaryMetric: "pass_rate", Tolerance: 0.05})
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if !decision.Pass {
		t.Fatalf("a 0.04 regression should pass a 0.05 tolerance: %+v", decision)
	}
	decision, err = Gate(e, plan, GatePolicy{PrimaryMetric: "pass_rate", Tolerance: 0.02})
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if decision.Pass {
		t.Fatalf("a 0.04 regression should fail a 0.02 tolerance: %+v", decision)
	}
	if len(decision.Reasons) == 0 || !strings.Contains(decision.Reasons[0], "non-inferiority") {
		t.Fatalf("tolerance reason is not explicit: %+v", decision)
	}
}

func TestGateRequiresArtifactFidelity(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	plan.Evaluation.RequireFidelity = true
	e := EvaluationResult{
		Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: plan.PrimaryInputSHA(), CandidateDigest: sha256Hex([]byte("candidate")),
		BaseMetrics:      map[string]float64{"pass_rate": 0.80},
		CandidateMetrics: map[string]float64{"pass_rate": 0.80},
		Decision:         "pass", RecordedAt: time.Now().UTC(),
	}
	decision, err := Gate(e, plan, GatePolicy{PrimaryMetric: "pass_rate", Tolerance: 0.05, RequireFidelity: true})
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if decision.Pass || len(decision.Reasons) == 0 || !strings.Contains(decision.Reasons[0], "fidelity") {
		t.Fatalf("missing fidelity should fail the gate: %+v", decision)
	}
	e.Fidelity = &FidelityEvidence{
		Schema: "model-forge.gguf-export-fidelity/v1", OK: true, TemplateOK: true,
		GGUFSHA256: e.CandidateDigest, TensorCountChecked: 10,
	}
	decision, err = Gate(e, plan, GatePolicy{PrimaryMetric: "pass_rate", Tolerance: 0.05, RequireFidelity: true})
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if !decision.Pass {
		t.Fatalf("valid fidelity should pass: %+v", decision)
	}
}

func TestGateCaseBudgetHandlesFiniteSuiteResolution(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	cases := make([]CaseResult, 24)
	for i := range cases {
		cases[i] = CaseResult{CaseID: "c", Passed: true, BasePassed: true, Metrics: map[string]float64{}}
	}
	// One additional pass failure and one additional refusal on an otherwise
	// passing case. A 2% rate guardrail is below 1/24, so the case budget is
	// the only honest policy for this suite.
	cases[0].Passed = false
	cases[1].Metrics["refusal"] = 1
	e := EvaluationResult{
		Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: plan.PrimaryInputSHA(), CandidateDigest: sha256Hex([]byte("candidate")),
		BaseMetrics:      map[string]float64{"pass_rate": 1.0, "refusal_rate": 0.0},
		CandidateMetrics: map[string]float64{"pass_rate": 23.0 / 24.0, "refusal_rate": 1.0 / 24.0},
		Cases:            cases, Decision: "pass", RecordedAt: time.Now().UTC(),
	}
	decision, err := Gate(e, plan, GatePolicy{
		PrimaryMetric: "pass_rate", Tolerance: 0.05,
		GuardrailCases: map[string]int{"pass_rate": 1, "refusal_rate": 1},
	})
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if !decision.Pass {
		t.Fatalf("one-case movements should fit a one-case budget: %+v", decision)
	}
	decision, err = Gate(e, plan, GatePolicy{
		PrimaryMetric: "pass_rate", Tolerance: 0.05,
		GuardrailCases: map[string]int{"pass_rate": 0, "refusal_rate": 0},
	})
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if decision.Pass {
		t.Fatalf("a zero-case budget should reject one-case movements: %+v", decision)
	}
}

func TestBaseWeightsSHAPrefersWeightsOverConfig(t *testing.T) {
	plan := Plan{Base: ArtifactPin{Files: []FilePin{
		{Path: "/base/config.json", SHA256: strings.Repeat("a", 64)},
		{Path: "/base/model.safetensors", SHA256: strings.Repeat("b", 64)},
	}}}
	if got := plan.BaseWeightsSHA(); got != strings.Repeat("b", 64) {
		t.Fatalf("BaseWeightsSHA = %s, want the model weights digest", got)
	}
	plan.Base.Files = []FilePin{{Path: "/base/config.json", SHA256: strings.Repeat("a", 64)}}
	if got := plan.BaseWeightsSHA(); got != "" {
		t.Fatalf("BaseWeightsSHA = %s, want empty when no weight file is pinned", got)
	}
}

func TestGateMinPrimaryFloor(t *testing.T) {
	input := testBuildInput(t, KindLoRASFT, time.Now().UTC())
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	e := EvaluationResult{
		Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: plan.PrimaryInputSHA(), CandidateDigest: sha256Hex([]byte("candidate")),
		BaseMetrics:      map[string]float64{"pass_rate": 0.30},
		CandidateMetrics: map[string]float64{"pass_rate": 0.55},
		Decision:         "pass", RecordedAt: time.Now().UTC(),
	}
	policy := GatePolicy{PrimaryMetric: "pass_rate", MinDelta: 0.03, MinPrimary: 0.70}
	decision, err := Gate(e, plan, policy)
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if decision.Pass {
		t.Fatalf("an improved but below-floor candidate passed: %+v", decision)
	}
	found := false
	for _, reason := range decision.Reasons {
		if strings.Contains(reason, "production floor") {
			found = true
		}
	}
	if !found {
		t.Fatalf("floor reason missing from %v", decision.Reasons)
	}
	e.CandidateMetrics["pass_rate"] = 0.74
	decision, err = Gate(e, plan, policy)
	if err != nil || !decision.Pass {
		t.Fatalf("above-floor gate = %+v, %v", decision, err)
	}
}
