package modelvariant

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func boolPointer(value bool) *bool        { return &value }
func floatPointer(value float64) *float64 { return &value }

func TestPEFTSFTEnginePassesPerformanceFlags(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	input := testBuildInput(t, KindLoRASFT, now)
	input.Overrides = &RecipeParameters{
		MaxSteps: 20,
		Performance: &TrainingPerformance{
			GradientCheckpointing: boolPointer(false),
			AttnImplementation:    "sdpa",
			TF32:                  boolPointer(true),
			Optim:                 "paged_adamw_8bit",
			LRSchedulerType:       "cosine",
			WarmupRatio:           floatPointer(0.03),
			DataloaderWorkers:     2,
			TorchCompile:          true,
			CompletionOnly:        true,
		},
	}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	invocation, err := (PEFTSFTEngine{}).Build(EngineContext{
		Plan: plan, Recipe: plan.Recipe, Step: plan.Steps[0],
		OutputPath: plan.Output.Path, WorkDir: filepath.Dir(plan.Output.Path),
		Env: []string{"MODEL_FORGE_PEFT_TRAINER=/bin/true"},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	joined := strings.Join(invocation.Args, " ")
	for _, want := range []string{
		"--max-steps 20",
		"--no-gradient-checkpointing",
		"--attn-implementation sdpa",
		"--tf32",
		"--optim paged_adamw_8bit",
		"--lr-scheduler-type cosine",
		"--warmup-ratio 0.03",
		"--dataloader-workers 2",
		"--torch-compile",
		"--completion-only",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("argv %q is missing %q", joined, want)
		}
	}
}

func TestTrainingPerformanceValidation(t *testing.T) {
	valid := RecipeParameters{
		Rank: 8, Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"q_proj"},
		Performance: &TrainingPerformance{AttnImplementation: "sdpa", Optim: "adamw_torch", WarmupRatio: floatPointer(0.03), DataloaderWorkers: 2},
	}
	if err := ValidateParameters(KindLoRASFT, valid); err != nil {
		t.Fatalf("valid performance rejected: %v", err)
	}
	cases := []RecipeParameters{
		{Rank: 8, Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"q_proj"}, Performance: &TrainingPerformance{AttnImplementation: "magic"}},
		{Rank: 8, Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"q_proj"}, Performance: &TrainingPerformance{Optim: "sgd"}},
		{Rank: 8, Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"q_proj"}, Performance: &TrainingPerformance{WarmupRatio: floatPointer(2)}},
		{Rank: 8, Alpha: 16, LearningRate: 0.0001, TargetModules: []string{"q_proj"}, Performance: &TrainingPerformance{DataloaderWorkers: 99}},
	}
	for index, params := range cases {
		if err := ValidateParameters(KindLoRASFT, params); err == nil {
			t.Fatalf("case %d: invalid performance was accepted", index)
		}
	}
}
