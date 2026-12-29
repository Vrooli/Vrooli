package modelvariant

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func audioCTCCatalog() Catalog {
	catalog := testCatalog()
	catalog.Recipes["wav2vec2-ctc-lora"] = Recipe{
		ID: "wav2vec2-ctc-lora", DisplayName: "Wav2Vec2 CTC LoRA",
		Kind: KindAudioCTCLoRA, Engine: "audio-ctc-lora",
		Description: "Adapt a pinned Wav2Vec2 CTC recognizer.",
		Inputs:      RecipeInputs{BaseFormats: []string{"safetensors"}, RequiresDataset: true, RequiresGPU: true},
		Parameters: RecipeParameters{
			Rank: 8, Alpha: 16, Dropout: 0.05, Epochs: 2, LearningRate: 0.0001,
			BatchSize: 2, GradientAccumulation: 4, TargetModules: []string{"q_proj", "v_proj"},
			Architecture: "wav2vec2_ctc", MaxAudioSeconds: 10, Seed: 42,
		},
		Outputs:      RecipeOutputs{Kind: "adapter", Format: "safetensors"},
		Requirements: RecipeRequirements{Tools: []string{"audio-ctc-lora-trainer"}, Platforms: []string{"linux/amd64"}},
		Evaluation:   RecipeEvaluation{Required: true, PrimaryMetric: "word_error_rate"},
		Rights:       RecipeRights{Redistribution: "review-required"},
		Provenance:   Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-08"},
	}
	return catalog
}

func TestAudioCTCLoRAPlanUsesDistinctAudioEngine(t *testing.T) {
	t.Setenv("MODEL_FORGE_AUDIO_CTC_TRAINER", "/bin/true")
	input := testBuildInput(t, KindAudioCTCLoRA, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	input.RecipeID = "wav2vec2-ctc-lora"
	input.Catalog = audioCTCCatalog()
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if got := plan.Steps[0]; got.Engine != "audio-ctc-lora" || got.Tool != "audio-ctc-lora-trainer" || got.Operation != string(KindAudioCTCLoRA) {
		t.Fatalf("audio route was not preserved in the plan: %+v", got)
	}
	if len(plan.RuntimeTargets) != 0 {
		t.Fatalf("training recipe inferred an unsupported serving runtime: %+v", plan.RuntimeTargets)
	}

	pinsPath := filepath.Join(filepath.Dir(plan.Output.Path), "dataset-file-pins.json")
	invocation, err := NewRegistry().BuildStepWithOptions(plan, plan.Steps[0], StepOptions{
		ResumeFrom:          filepath.Join(filepath.Dir(plan.Output.Path), "checkpoint-2"),
		DatasetFilePinsPath: pinsPath,
	})
	if err != nil {
		t.Fatalf("BuildStep: %v", err)
	}
	if invocation.Engine != "audio-ctc-lora" || invocation.Executable == "" {
		t.Fatalf("unexpected invocation: %+v", invocation)
	}
	joined := strings.Join(invocation.Args, " ")
	for _, want := range []string{
		"--base-model-id " + plan.Base.ModelID,
		"--base-revision " + plan.Base.Revision,
		"--dataset-id " + plan.Dataset.ID,
		"--dataset-revision " + plan.Dataset.Revision,
		"--dataset-split train",
		"--file-pins " + pinsPath,
		"--plan-sha256 " + plan.PlanSHA256,
		"--work-dir " + filepath.Dir(plan.Output.Path),
		"--max-audio-seconds 10",
		"--target-modules q_proj,v_proj",
		"--resume-from",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("argv %q is missing %q", joined, want)
		}
	}
}

func TestAudioCTCArgvRemainsBoundedForLargePinnedAudioDatasets(t *testing.T) {
	t.Setenv("MODEL_FORGE_AUDIO_CTC_TRAINER", "/bin/true")
	input := testBuildInput(t, KindAudioCTCLoRA, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	input.RecipeID = "wav2vec2-ctc-lora"
	input.Catalog = audioCTCCatalog()
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 12000; index++ {
		plan.Dataset.Files = append(plan.Dataset.Files, FilePin{
			Path:   "/dataset/audio/source-speaker-condition-utterance-" + strings.Repeat("x", 24) + ".wav",
			SHA256: strings.Repeat("a", 64), Bytes: 64044,
		})
	}
	pinsPath := "/jobs/audio-ctc/dataset-file-pins.json"
	invocation, err := NewRegistry().BuildStepWithOptions(plan, plan.Steps[0], StepOptions{DatasetFilePinsPath: pinsPath})
	if err != nil {
		t.Fatalf("large dataset invocation: %v", err)
	}
	joined := strings.Join(invocation.Args, " ")
	if len(joined) > 4096 {
		t.Fatalf("trainer argv grew to %d bytes for bounded file-pin handoff", len(joined))
	}
	if strings.Contains(joined, "source-speaker-condition-utterance") {
		t.Fatal("per-waveform paths leaked into argv instead of the pinned sidecar")
	}
}

func TestAudioCTCRequiresRuntimeFilePinManifest(t *testing.T) {
	t.Setenv("MODEL_FORGE_AUDIO_CTC_TRAINER", "/bin/true")
	input := testBuildInput(t, KindAudioCTCLoRA, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	input.RecipeID = "wav2vec2-ctc-lora"
	input.Catalog = audioCTCCatalog()
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewRegistry().BuildStep(plan, plan.Steps[0]); err == nil {
		t.Fatal("audio CTC engine accepted a missing runtime file-pin manifest")
	}
}

func TestRightsUseIncludesExplicitModelTrainingPermission(t *testing.T) {
	dir := t.TempDir()
	rights := testRights(t, dir, "rights.json", "CC-BY-4.0")
	rights.Uses = []RightsUse{UseModelTraining}
	if err := validateRightsPin(rights, false); err != nil {
		t.Fatalf("explicit model-training permission rejected: %v", err)
	}
	rights.Uses = []RightsUse{"unknown-training-purpose"}
	if err := validateRightsPin(rights, false); err == nil {
		t.Fatal("unknown rights use was accepted")
	}
}

func TestAudioCTCLoRAProbeRequiresPinnedTrainer(t *testing.T) {
	missing := (AudioCTCLoRAEngine{}).Probe(EngineEnv{
		Getenv: func(string) string { return "" }, LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
	})
	if missing.Ready || len(missing.Notes) == 0 {
		t.Fatalf("missing trainer was not reported: %+v", missing)
	}
	ready := (AudioCTCLoRAEngine{}).Probe(EngineEnv{
		Getenv: func(key string) string {
			if key == "MODEL_FORGE_AUDIO_CTC_TRAINER" {
				return "/bin/true"
			}
			return ""
		},
		LookPath: exec.LookPath,
	})
	if !ready.Ready {
		t.Fatalf("pinned trainer was not found: %+v", ready)
	}
}

func TestAudioCTCLoRARequiresExplicitArchitectureAndDuration(t *testing.T) {
	valid := audioCTCCatalog().Recipes["wav2vec2-ctc-lora"].Parameters
	if err := ValidateParameters(KindAudioCTCLoRA, valid); err != nil {
		t.Fatalf("valid recipe rejected: %v", err)
	}
	for name, bad := range map[string]RecipeParameters{
		"missing architecture": func() RecipeParameters { p := valid; p.Architecture = ""; return p }(),
		"wrong architecture":   func() RecipeParameters { p := valid; p.Architecture = "whisper"; return p }(),
		"missing duration":     func() RecipeParameters { p := valid; p.MaxAudioSeconds = 0; return p }(),
		"duration above bound": func() RecipeParameters { p := valid; p.MaxAudioSeconds = 61; return p }(),
		"quantized base":       func() RecipeParameters { p := valid; p.QuantizationBits = 4; return p }(),
	} {
		if err := ValidateParameters(KindAudioCTCLoRA, bad); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAudioCTCCapacityScalesWithDuration(t *testing.T) {
	input := testBuildInput(t, KindAudioCTCLoRA, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	input.RecipeID = "wav2vec2-ctc-lora"
	input.Catalog = audioCTCCatalog()
	short, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	short.Base.Files[0].Bytes = 2 << 30
	short.Recipe.Requirements = RecipeRequirements{}
	shortEstimate, err := EstimateCapacity(short)
	if err != nil {
		t.Fatal(err)
	}
	long := short
	long.Recipe.Parameters.MaxAudioSeconds = 20
	long.Recipe.Requirements = RecipeRequirements{}
	longEstimate, err := EstimateCapacity(long)
	if err != nil {
		t.Fatal(err)
	}
	if longEstimate.VRAMPeakBytes <= shortEstimate.VRAMPeakBytes || longEstimate.RAMPeakBytes <= shortEstimate.RAMPeakBytes {
		t.Fatalf("audio capacity failed to scale with duration: short=%+v long=%+v", shortEstimate, longEstimate)
	}
}

func TestSpeechErrorGate(t *testing.T) {
	for _, metric := range []string{"word_error_rate", "wer", "character_error_rate", "cer"} {
		t.Run(metric, func(t *testing.T) {
			pin := EvaluationPin{SuiteID: "speech", SuiteRevision: "1", CaseManifestSHA: strings.Repeat("1", 64), GraderRevision: "1", Split: "heldout", PrimaryMetric: metric}
			plan := Plan{JobID: "speech", Evaluation: pin}
			ev := EvaluationResult{Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: pin.SuiteID, SuiteRevision: pin.SuiteRevision, CaseManifestSHA: pin.CaseManifestSHA, GraderRevision: pin.GraderRevision, Split: pin.Split, BaseDigest: strings.Repeat("b", 64), CandidateDigest: strings.Repeat("c", 64), Decision: "pass", RecordedAt: time.Now().UTC()}
			for _, tc := range []struct {
				base, candidate, limit float64
				pass                   bool
			}{
				{.3543, .2784, 0, true}, {.2784, .3543, 0, false}, {.3543, .2784, .28, true}, {.3543, .2784, .27, false},
			} {
				ev.BaseMetrics = map[string]float64{metric: tc.base, "accuracy": .9}
				ev.CandidateMetrics = map[string]float64{metric: tc.candidate, "accuracy": .91}
				policy := GatePolicyFor(plan)
				policy.MinPrimary = tc.limit
				d, err := Gate(ev, plan, policy)
				if err != nil || d.Pass != tc.pass {
					t.Errorf("primary %+v got %+v err %v", tc, d, err)
				}
				if tc.limit == 0 {
					d, err = Gate(ev, plan, GatePolicy{PrimaryMetric: "accuracy", Guardrails: map[string]float64{metric: 0}})
					if err != nil || d.Pass != tc.pass {
						t.Errorf("guardrail %+v got %+v err %v", tc, d, err)
					}
				}
			}
		})
	}
}
