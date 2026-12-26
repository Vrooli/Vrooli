package modelvariant

import (
	"errors"
	"strings"
	"testing"
)

func TestQualifyReadyOnDeclaredHost(t *testing.T) {
	recipe := testQualificationRecipe()
	env := EngineEnv{
		Getenv: func(key string) string {
			if key == "MODEL_FORGE_PEFT_TRAINER" {
				return "/opt/trainer"
			}
			return ""
		},
		LookPath: func(name string) (string, error) { return name, nil },
	}
	qualification := Qualify(NewRegistry(), recipe, env, "linux/amd64", true)
	if !qualification.Ready || len(qualification.Issues) != 0 {
		t.Fatalf("qualification = %+v", qualification)
	}
	if !qualification.PlatformSupported || !qualification.GPUDetected {
		t.Fatalf("host facts = %+v", qualification)
	}
}

func TestQualifyReportsPlatformGPUAndToolIssues(t *testing.T) {
	recipe := testQualificationRecipe()
	env := EngineEnv{
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
	}
	qualification := Qualify(NewRegistry(), recipe, env, "darwin/arm64", false)
	if qualification.Ready {
		t.Fatalf("qualification unexpectedly ready: %+v", qualification)
	}
	codes := map[string]bool{}
	for _, issue := range qualification.Issues {
		codes[issue.Code] = true
		if strings.TrimSpace(issue.Message) == "" {
			t.Errorf("issue %q has no message", issue.Code)
		}
	}
	for _, want := range []string{"unsupported_platform", "gpu_unavailable", "missing_tool"} {
		if !codes[want] {
			t.Errorf("missing issue %q in %+v", want, qualification.Issues)
		}
	}
}

func TestQualifyAllowsOSOnlyPlatformDeclaration(t *testing.T) {
	if !platformAllowed([]string{"linux"}, "linux/amd64") {
		t.Fatal("OS-only platform declaration was rejected")
	}
	if platformAllowed([]string{"linux/amd64"}, "darwin/arm64") {
		t.Fatal("different platform was accepted")
	}
	if !platformAllowed(nil, "windows/amd64") {
		t.Fatal("an empty platform declaration should accept every host")
	}
}

func TestQualifyRejectsUnknownEngine(t *testing.T) {
	recipe := testQualificationRecipe()
	recipe.Engine = "not-an-engine"
	qualification := Qualify(NewRegistry(), recipe, EngineEnv{}, "linux/amd64", true)
	if qualification.Ready || qualification.Issues[0].Code != "engine_unknown" {
		t.Fatalf("qualification = %+v", qualification)
	}
}

func testQualificationRecipe() Recipe {
	return Recipe{
		ID: "lora-sft", Kind: KindLoRASFT, Engine: "peft-sft",
		Inputs:       RecipeInputs{BaseFormats: []string{"safetensors"}, RequiresDataset: true, RequiresGPU: true},
		Outputs:      RecipeOutputs{Kind: "adapter", Format: "safetensors"},
		Requirements: RecipeRequirements{Tools: []string{"peft-trainer"}, Platforms: []string{"linux/amd64"}},
	}
}
