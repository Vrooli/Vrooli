package modelvariant

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func imageCatalog() Catalog {
	catalog := testCatalog()
	catalog.Recipes["image-lora-sft"] = Recipe{
		ID: "image-lora-sft", DisplayName: "Image LoRA SFT", Kind: KindImageLoRASFT, Engine: "diffusers-lora",
		Description: "Train a diffusion adapter on a pinned image dataset.",
		Inputs:      RecipeInputs{BaseFormats: []string{"safetensors"}, RequiresDataset: true, RequiresGPU: true},
		Parameters: RecipeParameters{
			Rank: 8, Alpha: 16, Dropout: 0.05, Epochs: 4, LearningRate: 0.0001, BatchSize: 1,
			GradientAccumulation: 4, MaxSeqLen: 77, TargetModules: []string{"to_q", "to_k", "to_v", "to_out.0"},
			Resolution: 512, Architecture: "sd15",
		},
		Outputs: RecipeOutputs{Kind: "adapter", Format: "safetensors", Serving: []string{"image-tools"}},
		Requirements: RecipeRequirements{
			Tools: []string{"image-lora-trainer"}, MinVRAMGB: 12, MinRAMGB: 24, MinDiskGB: 20,
		},
		Evaluation: RecipeEvaluation{Required: true, PrimaryMetric: "concept_similarity", MinDelta: 0.02},
		Rights:     RecipeRights{Redistribution: "allowed-with-obligations"},
		Provenance: Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	return catalog
}

func TestBuildImageLoRAPlanPinsDiffusionTrainer(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	input := testBuildInput(t, KindImageLoRASFT, now)
	input.RecipeID = "image-lora-sft"
	input.Catalog = imageCatalog()
	input.Evaluation.PrimaryMetric = "concept_similarity"
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if len(plan.Steps) != 1 {
		t.Fatalf("steps = %d, want 1", len(plan.Steps))
	}
	step := plan.Steps[0]
	if step.Tool != "image-lora-trainer" || step.Engine != "diffusers-lora" || step.OutputKind != "adapter" {
		t.Fatalf("unexpected image step: %+v", step)
	}
	if plan.Recipe.Kind != KindImageLoRASFT {
		t.Fatalf("kind = %s", plan.Recipe.Kind)
	}
	if len(plan.Tools) != 1 || plan.Tools[0].Name != "image-lora-trainer" {
		t.Fatalf("tools = %+v", plan.Tools)
	}
	if len(plan.RuntimeTargets) != 1 || plan.RuntimeTargets[0].Name != "image-tools" {
		t.Fatalf("runtime targets = %+v", plan.RuntimeTargets)
	}
}

func TestImageLoRAEngineBuildsDiffusersArgv(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	input := testBuildInput(t, KindImageLoRASFT, now)
	input.RecipeID = "image-lora-sft"
	input.Catalog = imageCatalog()
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	invocation, err := (ImageLoRAEngine{}).Build(EngineContext{
		Plan: plan, Recipe: plan.Recipe, Step: plan.Steps[0],
		OutputPath: plan.Output.Path, WorkDir: filepath.Dir(plan.Output.Path),
		Env: []string{"MODEL_FORGE_IMAGE_LORA_TRAINER=/bin/true"},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if invocation.Engine != "diffusers-lora" || !strings.Contains(invocation.Executable, "true") {
		t.Fatalf("invocation = %+v", invocation)
	}
	joined := strings.Join(invocation.Args, " ")
	for _, want := range []string{"--resolution 512", "--architecture sd15", "--target-modules to_q,to_k,to_v,to_out.0", "--dataset-split train"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("argv %q is missing %q", joined, want)
		}
	}
}

func TestImageLoRAEngineProbeRequiresPinnedTrainer(t *testing.T) {
	report := (ImageLoRAEngine{}).Probe(EngineEnv{
		Getenv:   func(key string) string { return "" },
		LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
	})
	if report.Ready {
		t.Fatal("probe reported ready without a pinned trainer")
	}
	if len(report.Notes) == 0 {
		t.Fatal("probe did not explain the missing trainer")
	}
	ready := (ImageLoRAEngine{}).Probe(EngineEnv{
		Getenv: func(key string) string {
			if key == "MODEL_FORGE_IMAGE_LORA_TRAINER" {
				return "/bin/true"
			}
			return ""
		},
		LookPath: exec.LookPath,
	})
	if !ready.Ready {
		t.Fatalf("probe did not find the pinned trainer: %+v", ready)
	}
}

func TestImageLoRAValidationRejectsBadEnvelope(t *testing.T) {
	valid := RecipeParameters{
		Rank: 8, Alpha: 16, Dropout: 0.05, LearningRate: 0.0001,
		TargetModules: []string{"to_q"}, Resolution: 512, Architecture: "sd15",
	}
	if err := ValidateParameters(KindImageLoRASFT, valid); err != nil {
		t.Fatalf("valid parameters rejected: %v", err)
	}
	cases := map[string]RecipeParameters{
		"resolution":   {Rank: 8, Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"to_q"}, Resolution: 500, Architecture: "sd15"},
		"architecture": {Rank: 8, Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"to_q"}, Resolution: 512},
		"targets":      {Rank: 8, Alpha: 16, LearningRate: 0.0001, Resolution: 512, Architecture: "sd15"},
		"rank":         {Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"to_q"}, Resolution: 512, Architecture: "sd15"},
	}
	for name, params := range cases {
		if err := ValidateParameters(KindImageLoRASFT, params); err == nil {
			t.Fatalf("%s: invalid parameters were accepted", name)
		}
	}
}

func TestArtifactSourceFindsDiffusersRoot(t *testing.T) {
	root := t.TempDir()
	files := []string{
		filepath.Join(root, "model_index.json"),
		filepath.Join(root, "unet", "diffusion_pytorch_model.safetensors"),
		filepath.Join(root, "vae", "diffusion_pytorch_model.safetensors"),
		filepath.Join(root, "tokenizer", "vocab.json"),
	}
	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := artifactSource(files)
	if err != nil {
		t.Fatal(err)
	}
	if got != root {
		t.Fatalf("artifactSource = %q, want %q", got, root)
	}
}
