package modelvariant

import (
	"strings"
	"testing"
	"time"
)

func TestEstimateCapacitySeparatesTrainingTechniques(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	base := testBuildInput(t, KindLoRASFT, now)
	// A 2 GiB bf16 artifact is about a 1B-parameter model.
	base.Base.Files[0].Bytes = 2 << 30
	base.Capacity = Capacity{RAMPeakBytes: 1, VRAMPeakBytes: 1, CPUMilli: 1, DiskPaths: base.Capacity.DiskPaths}
	loraPlan, err := BuildPlan(base)
	if err != nil {
		t.Fatal(err)
	}
	// Compare the technique-specific model without recipe floors so the
	// difference is visible rather than clamped to the same 12 GiB minimum.
	loraPlan.Recipe.Requirements = RecipeRequirements{}
	lora, err := EstimateCapacity(loraPlan)
	if err != nil {
		t.Fatalf("EstimateCapacity lora: %v", err)
	}
	if lora.VRAMPeakBytes <= (2<<30) || lora.RAMPeakBytes <= 0 || lora.DiskPeakBytes <= 0 {
		t.Fatalf("lora estimate is not conservative: %+v", lora)
	}
	if !lora.GPURequired {
		t.Fatal("lora should require a GPU")
	}
	if len(lora.Breakdown) < 5 {
		t.Fatalf("estimate has no useful breakdown: %+v", lora.Breakdown)
	}

	qloraInput := base
	qloraInput.Overrides = &RecipeParameters{QuantizationBits: 4}
	qloraPlan, err := BuildPlan(qloraInput)
	if err != nil {
		t.Fatal(err)
	}
	qloraPlan.Recipe.Requirements = RecipeRequirements{}
	qlora, err := EstimateCapacity(qloraPlan)
	if err != nil {
		t.Fatal(err)
	}
	if qlora.VRAMPeakBytes >= lora.VRAMPeakBytes {
		t.Fatalf("qlora VRAM %d should be lower than lora %d", qlora.VRAMPeakBytes, lora.VRAMPeakBytes)
	}

	abliterateInput := base
	abliterateInput.RecipeID = "abliterate-noslop"
	abliterateInput.Dataset = nil
	abliteratePlan, err := BuildPlan(abliterateInput)
	if err != nil {
		t.Fatal(err)
	}
	abliterate, err := EstimateCapacity(abliteratePlan)
	if err != nil {
		t.Fatal(err)
	}
	if abliterate.VRAMPeakBytes <= lora.VRAMPeakBytes {
		t.Fatalf("abliterate should hold two full copies: %d vs %d", abliterate.VRAMPeakBytes, lora.VRAMPeakBytes)
	}

	quantizeInput := testBuildInput(t, KindQuantize, now)
	quantizeInput.Base.Files[0].Bytes = 2 << 30
	quantizeInput.Capacity = Capacity{RAMPeakBytes: 1, VRAMPeakBytes: 1, CPUMilli: 1, DiskPaths: quantizeInput.Capacity.DiskPaths}
	quantizePlan, err := BuildPlan(quantizeInput)
	if err != nil {
		t.Fatal(err)
	}
	quantize, err := EstimateCapacity(quantizePlan)
	if err != nil {
		t.Fatal(err)
	}
	if quantize.GPURequired {
		t.Fatal("llama-quantize should not require a GPU by default")
	}
}

func TestEffectiveCapacityKeepsMeasuredDeclaredPeaks(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	input := testBuildInput(t, KindLoRASFT, now)
	diskPaths := input.Capacity.DiskPaths
	input.Capacity = Capacity{RAMPeakBytes: 1 << 50, VRAMPeakBytes: 1 << 49, CPUMilli: 12000, GPURequired: true, DiskPaths: diskPaths}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	effective, estimate, err := EffectiveCapacity(plan)
	if err != nil {
		t.Fatal(err)
	}
	if effective.RAMPeakBytes != 1<<50 || effective.VRAMPeakBytes != 1<<49 || effective.CPUMilli != 12000 {
		t.Fatalf("declared peaks were not preserved: %+v", effective)
	}
	if effective.VRAMPeakBytes < estimate.VRAMPeakBytes {
		t.Fatal("effective capacity is lower than the heuristic estimate")
	}
	if !strings.Contains(strings.Join(effective.Notes, " "), "heuristic estimate") {
		t.Fatalf("effective capacity did not explain its basis: %+v", effective.Notes)
	}
}

func TestEstimateCapacityRejectsUnknownKind(t *testing.T) {
	plan := Plan{Recipe: Recipe{Kind: RecipeKind("not-real")}}
	if _, err := EstimateCapacity(plan); err == nil {
		t.Fatal("unknown recipe kind was accepted")
	}
}

func TestEstimateCapacityModelsImageLoRAResolution(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	input := testBuildInput(t, KindImageLoRASFT, now)
	input.RecipeID = "image-lora-sft"
	input.Catalog = imageCatalog()
	input.Base.Files[0].Bytes = 4 << 30
	input.Capacity = Capacity{RAMPeakBytes: 1, VRAMPeakBytes: 1, CPUMilli: 1, DiskPaths: input.Capacity.DiskPaths}
	basePlan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	basePlan.Recipe.Requirements = RecipeRequirements{}
	base, err := EstimateCapacity(basePlan)
	if err != nil {
		t.Fatalf("EstimateCapacity image: %v", err)
	}
	if !base.GPURequired || base.VRAMPeakBytes <= (2<<30) {
		t.Fatalf("image estimate is not conservative: %+v", base)
	}
	names := map[string]bool{}
	for _, component := range base.Breakdown {
		names[component.Name] = true
	}
	if !names["diffusion base (fp16)"] || !names["diffusion activations"] {
		t.Fatalf("image breakdown is missing its dominant terms: %+v", base.Breakdown)
	}

	high := input
	high.Overrides = &RecipeParameters{Resolution: 768}
	highPlan, err := BuildPlan(high)
	if err != nil {
		t.Fatal(err)
	}
	highPlan.Recipe.Requirements = RecipeRequirements{}
	larger, err := EstimateCapacity(highPlan)
	if err != nil {
		t.Fatal(err)
	}
	if larger.VRAMPeakBytes <= base.VRAMPeakBytes {
		t.Fatalf("a larger resolution must increase VRAM: %d vs %d", larger.VRAMPeakBytes, base.VRAMPeakBytes)
	}
}
