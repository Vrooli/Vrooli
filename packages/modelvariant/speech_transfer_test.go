package modelvariant

import (
	"strings"
	"testing"
	"time"
)

func TestSpeechTransferGuardrails(t *testing.T) {
	// A paired correction learned to undo the simulated excitation, while
	// adding errors on both independent recorded speech cohorts.
	const primary = "word_error_rate"
	const whisper = "word_error_rate.whisper"
	const ordinary = "word_error_rate.ordinary"
	pin := EvaluationPin{
		SuiteID: "speech-transfer", SuiteRevision: "1", CaseManifestSHA: strings.Repeat("1", 64),
		GraderRevision: "1", Split: "test", PrimaryMetric: primary,
		Guardrails: map[string]float64{whisper: 0, ordinary: 0},
	}
	plan := Plan{JobID: "transfer", Evaluation: pin}
	ev := EvaluationResult{
		Schema: EvaluationSchema, JobID: plan.JobID, SuiteID: pin.SuiteID, SuiteRevision: pin.SuiteRevision,
		CaseManifestSHA: pin.CaseManifestSHA, GraderRevision: pin.GraderRevision, Split: pin.Split,
		BaseDigest: strings.Repeat("a", 64), CandidateDigest: strings.Repeat("b", 64),
		Decision: "pass", RecordedAt: time.Now().UTC(),
		BaseMetrics:      map[string]float64{primary: 266. / 453, whisper: 5485. / 6465, ordinary: 784. / 4543},
		CandidateMetrics: map[string]float64{primary: 213. / 453, whisper: 5626. / 6465, ordinary: 816. / 4543}}
	check := func(pass bool, count int) GateDecision {
		t.Helper()
		d, err := Gate(ev, plan, GatePolicyFor(plan))
		if err != nil || d.Pass != pass || len(d.Reasons) != count {
			t.Fatalf("gate %+v, err %v", d, err)
		}
		return d
	}
	d := check(false, 2)
	if d.Deltas[primary] <= 0 || d.Deltas[ordinary] >= 0 || d.Deltas[whisper] >= 0 {
		t.Fatalf("wrong transfer directions: %+v", d)
	}
	// A case budget cannot be inferred from pooled edit rates. Even with
	// no per-case rows it must never silently disable the rate guardrail.
	plan.Evaluation.GuardrailCases = map[string]int{whisper: 0}
	check(false, 2)
	plan.Evaluation.GuardrailCases = nil
	ev.CandidateMetrics[ordinary] = ev.BaseMetrics[ordinary]
	check(false, 1)
	ev.CandidateMetrics[whisper] = ev.BaseMetrics[whisper] - .01
	check(true, 0)
	delete(ev.CandidateMetrics, whisper)
	check(false, 1)
}

func TestCohortMetricDirection(t *testing.T) {
	for _, name := range []string{"word_error_rate.whisper", "WER.cafe", "cer.quiet", "character_error_rate.ordinary", "false_insertion_rate", "false_insertion_rate.background"} {
		if !IsLowerBetterMetric(name) {
			t.Errorf("missed error metric %q", name)
		}
		if isLowerBetter(name, map[string]bool{name: false}) {
			t.Errorf("ignored explicit override for %q", name)
		}
	}
	for _, name := range []string{"accuracy.whisper", "wer_improvement", "wer.", "cost.efficiency"} {
		if IsLowerBetterMetric(name) {
			t.Errorf("unrelated or incomplete metric %q", name)
		}
	}
}

func TestRecipeSpeechGuardrailsSurvivePlanning(t *testing.T) {
	const whisper = "word_error_rate.whisper"
	const ordinary = "word_error_rate.ordinary"
	input := testBuildInput(t, KindAudioCTCLoRA, time.Now().UTC())
	input.RecipeID = "wav2vec2-ctc-lora"
	input.Catalog = audioCTCCatalog()
	recipe := input.Catalog.Recipes[input.RecipeID]
	recipe.Evaluation.Guardrails = map[string]float64{whisper: 0, ordinary: .02}
	recipe.Evaluation.SpeechRateCeilings = map[string]float64{ordinary: .25}
	input.Catalog.Recipes[input.RecipeID] = recipe
	input.Evaluation.PrimaryMetric = "word_error_rate"
	input.Evaluation.Guardrails = map[string]float64{ordinary: .01, "latency_ms": 15}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	guards := plan.Evaluation.Guardrails
	if len(guards) != 3 || guards[whisper] != 0 || guards[ordinary] != .01 || guards["latency_ms"] != 15 {
		t.Fatalf("lost recipe or plan limits: %v", guards)
	}
	if len(input.Evaluation.Guardrails) != 2 {
		t.Fatal("builder mutated caller policy")
	}
	policy := GatePolicyFor(plan)
	policy.Guardrails[whisper] = .1
	if plan.Evaluation.Guardrails[whisper] != 0 {
		t.Fatal("gate override mutated the pinned plan")
	}
	if plan.Evaluation.SpeechRateCeilings[ordinary] != .25 {
		t.Fatal("missing recipe ceiling")
	}
	delete(plan.Evaluation.SpeechRateCeilings, ordinary)
	plan.PlanSHA256, err = PlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidatePlan(plan); err == nil || !strings.Contains(err.Error(), ordinary) {
		t.Fatalf("lost ceiling accepted: %v", err)
	}
	plan.Evaluation.SpeechRateCeilings[ordinary] = .20
	delete(guards, whisper)
	plan.PlanSHA256, err = PlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidatePlan(plan); err == nil || !strings.Contains(err.Error(), whisper) {
		t.Fatalf("missing recipe limit accepted: %v", err)
	}
	input.Evaluation.Guardrails[whisper] = .1
	if _, err = BuildPlan(input); err == nil || !strings.Contains(err.Error(), whisper) {
		t.Fatalf("weaker limit accepted: %v", err)
	}
}
