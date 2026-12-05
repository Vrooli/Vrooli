package adaptercatalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestServingMatrixIsHonest(t *testing.T) {
	tests := []struct {
		kind   Kind
		format string
		target Target
		mode   Mode
	}{
		{KindLoRA, "gguf", TargetLlamaCPP, ModeHotLoad},
		{KindLoRA, "safetensors", TargetLlamaCPP, ModeMergeRequired},
		{KindLoRA, "safetensors", TargetOllama, ModeDerivedModel},
		{KindLoRA, "gguf", TargetOllama, ModeDerivedModel},
		{KindLoRA, "safetensors", TargetVLLM, ModeHotLoad},
		{KindLoRA, "gguf", TargetVLLM, ModeUnsupported},
		{KindLoRA, "safetensors", TargetAIGateway, ModeViaProvider},
		{KindLoRA, "safetensors", TargetImageTools, ModeUnsupported},
	}
	for _, test := range tests {
		support := SupportFor(test.kind, test.format, test.target)
		if support.Mode != test.mode {
			t.Errorf("%s/%s on %s = %s, want %s (%s)", test.kind, test.format, test.target, support.Mode, test.mode, support.Evidence)
		}
		if strings.TrimSpace(support.Evidence) == "" {
			t.Errorf("%s/%s on %s has no evidence", test.kind, test.format, test.target)
		}
	}
}

func TestFromPlanAndStore(t *testing.T) {
	dir := t.TempDir()
	plan := testAdapterPlan(t, dir)
	artifact, artifactPath := testArtifact(t, dir, plan)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	adapter, err := FromPlan(plan, artifact, FromPlanOptions{VariantID: "character-lora", Now: now, VerifyArtifact: true})
	if err != nil {
		t.Fatalf("FromPlan: %v", err)
	}
	if adapter.Kind != KindLoRA || adapter.BaseDigest != plan.PrimaryInputSHA() {
		t.Fatalf("adapter = %+v", adapter)
	}
	if adapter.Rank != 8 || adapter.Alpha != 16 || len(adapter.TargetModules) != 2 {
		t.Fatalf("adapter parameters = rank %d alpha %d modules %v", adapter.Rank, adapter.Alpha, adapter.TargetModules)
	}
	if !adapter.Ready || adapter.Pending != "" {
		t.Fatalf("adapter readiness = %+v", adapter)
	}
	if adapter.Digest == "" {
		t.Fatal("adapter has no digest")
	}
	again, err := FromPlan(plan, artifact, FromPlanOptions{VariantID: "character-lora", Now: now.Add(time.Hour), VerifyArtifact: true})
	if err != nil {
		t.Fatal(err)
	}
	if again.Digest != adapter.Digest {
		t.Fatalf("adapter digest changed with time: %s vs %s", adapter.Digest, again.Digest)
	}

	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.Now = func() time.Time { return now }
	registered, err := store.Register(context.Background(), adapter)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if registered.Digest != adapter.Digest {
		t.Fatalf("registered digest = %s, want %s", registered.Digest, adapter.Digest)
	}
	if _, err := store.Register(context.Background(), adapter); err != nil {
		t.Fatalf("idempotent Register: %v", err)
	}
	loaded, err := store.Get(context.Background(), adapter.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if loaded.Artifact.Files[0].Path != artifactPath {
		t.Fatalf("loaded artifact = %+v", loaded.Artifact)
	}
	items, err := store.List(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("List = %v, %v", items, err)
	}

	conflict := adapter
	conflict.Name = "different content"
	conflict.Digest = ""
	if _, err := store.Register(context.Background(), conflict); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("conflicting Register error = %v", err)
	}
}

func TestFromPlanRejectsTamperedArtifact(t *testing.T) {
	dir := t.TempDir()
	plan := testAdapterPlan(t, dir)
	artifact, artifactPath := testArtifact(t, dir, plan)
	if err := os.WriteFile(artifactPath, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := FromPlan(plan, artifact, FromPlanOptions{VariantID: "adapter-1", VerifyArtifact: true}); err == nil {
		t.Fatal("tampered artifact was accepted")
	}
}

func TestValidateNotReadyRequiresPending(t *testing.T) {
	dir := t.TempDir()
	plan := testAdapterPlan(t, dir)
	artifact, _ := testArtifact(t, dir, plan)
	adapter, err := FromPlan(plan, artifact, FromPlanOptions{VariantID: "adapter-1", VerifyArtifact: true})
	if err != nil {
		t.Fatal(err)
	}
	adapter.Ready = false
	adapter.Pending = ""
	if err := Validate(adapter); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatalf("error = %v, want pending refusal", err)
	}
}

func TestStoreRejectsInvalidRecord(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	invalid := Adapter{Schema: Schema, ID: "x", Kind: KindLoRA}
	if _, err := store.Register(context.Background(), invalid); err == nil {
		t.Fatal("invalid adapter was accepted")
	}
}

func testAdapterPlan(t *testing.T, dir string) modelvariant.Plan {
	t.Helper()
	rights := modelvariant.RightsPin{
		Ref: filepath.Join(dir, "rights.json"), SHA256: strings.Repeat("a", 64),
		License: "Apache-2.0", Classification: "unrestricted",
		Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
	base := modelvariant.ArtifactPin{
		ModelID: "Qwen/Qwen3-1.7B", Source: "https://huggingface.co/Qwen/Qwen3-1.7B",
		Revision: strings.Repeat("b", 40), Format: "safetensors",
		Files:  []modelvariant.FilePin{{Path: filepath.Join(dir, "base.safetensors"), SHA256: strings.Repeat("c", 64), Bytes: 1}},
		Rights: rights,
	}
	dataset := &modelvariant.DatasetManifest{
		Schema: modelvariant.DatasetSchema, ID: "traces", Revision: strings.Repeat("d", 40),
		CreatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		Source:    "operator traces", License: "Apache-2.0", Rights: rights,
		Splits: map[string]modelvariant.Split{
			"train": {Files: []modelvariant.FilePin{{Path: filepath.Join(dir, "train.jsonl"), SHA256: strings.Repeat("e", 64), Bytes: 1}}},
		},
		Scrub:      modelvariant.ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "operator"},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	plan, err := modelvariant.BuildPlan(modelvariant.BuildInput{
		JobID: "job-adapter", ExperimentID: "exp-adapter", ArmID: "arm-adapter", Role: "code.local",
		RecipeID: "lora-sft", Catalog: testCatalog(), Base: base, Dataset: dataset, DatasetSplit: "train",
		Evaluation: modelvariant.EvaluationPin{
			SuiteID: "suite", SuiteRevision: strings.Repeat("f", 40), CaseManifestSHA: strings.Repeat("1", 64),
			Split: "heldout", GraderRevision: strings.Repeat("2", 40), PrimaryMetric: "pass_rate", MinDelta: 0.01,
		},
		Output: modelvariant.ArtifactTarget{Path: filepath.Join(dir, "out", "adapter.safetensors"), Format: "safetensors", Kind: "adapter"},
		Capacity: modelvariant.Capacity{
			RAMPeakBytes: 1 << 30, VRAMPeakBytes: 1 << 30, GPURequired: true,
			DiskPaths: []modelvariant.DiskPath{{Path: dir, Role: "work", PeakBytes: 1 << 20}},
		},
		Rights: rights, BaseRights: rights, Now: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	return plan
}

func testArtifact(t *testing.T, dir string, plan modelvariant.Plan) (modelvariant.ArtifactPin, string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(plan.Output.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := []byte("adapter weights")
	if err := os.WriteFile(plan.Output.Path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return modelvariant.ArtifactPin{
		ModelID: "candidate-adapter", Source: "model-forge://test/adapter",
		Revision: strings.Repeat("3", 40), Format: "safetensors",
		Files:  []modelvariant.FilePin{{Path: plan.Output.Path, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}},
		Rights: plan.Rights,
	}, plan.Output.Path
}

func testCatalog() modelvariant.Catalog {
	provenance := modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"}
	return modelvariant.Catalog{Schema: modelvariant.CatalogSchema, Recipes: map[string]modelvariant.Recipe{
		"lora-sft": {
			ID: "lora-sft", DisplayName: "LoRA SFT", Kind: modelvariant.KindLoRASFT, Engine: "peft-sft",
			Description: "Fixture adapter recipe.",
			Inputs:      modelvariant.RecipeInputs{BaseFormats: []string{"safetensors"}, RequiresDataset: true, RequiresGPU: true},
			Parameters: modelvariant.RecipeParameters{
				Rank: 8, Alpha: 16, Dropout: 0.05, Epochs: 1, LearningRate: 0.0002,
				BatchSize: 1, GradientAccumulation: 1, MaxSeqLen: 128, TargetModules: []string{"q_proj", "v_proj"},
			},
			Outputs:      modelvariant.RecipeOutputs{Kind: "adapter", Format: "safetensors", Serving: []string{"ollama", "llama-cpp-server"}},
			Requirements: modelvariant.RecipeRequirements{Tools: []string{"peft-trainer"}, Platforms: []string{"linux/amd64"}},
			Evaluation:   modelvariant.RecipeEvaluation{Required: true, PrimaryMetric: "pass_rate", MinDelta: 0.01},
			Rights:       modelvariant.RecipeRights{Redistribution: "allowed-with-obligations"},
			Provenance:   provenance,
		},
	}}
}

func TestFromPlanRejectsImageAdapterRecipe(t *testing.T) {
	dir := t.TempDir()
	plan := testAdapterPlan(t, dir)
	plan.Recipe.Outputs.Serving = []string{"image-tools"}
	digest, err := modelvariant.PlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.PlanSHA256 = digest
	artifact, _ := testArtifact(t, dir, plan)
	if _, err := FromPlan(plan, artifact, FromPlanOptions{VariantID: "image-adapter"}); err == nil || !strings.Contains(err.Error(), "image adapters") {
		t.Fatalf("error = %v, want image-tools refusal", err)
	}
}

func TestTextAdapterRecipe(t *testing.T) {
	if !TextAdapterRecipe(modelvariant.Recipe{Outputs: modelvariant.RecipeOutputs{Serving: []string{"ollama"}}}) {
		t.Fatal("ollama recipe was not recognized")
	}
	if TextAdapterRecipe(modelvariant.Recipe{Outputs: modelvariant.RecipeOutputs{Serving: []string{"image-tools"}}}) {
		t.Fatal("image-tools recipe was recognized as a text adapter")
	}
}
