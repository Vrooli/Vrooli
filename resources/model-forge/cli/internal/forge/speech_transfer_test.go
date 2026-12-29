package forge

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestSpeechRecipeTransferGate(t *testing.T) {
	dir := t.TempDir()
	input := testPlanInput(t, dir)
	input.RecipeID = "wav2vec2-ctc-lora"
	input.Evaluation.SuiteID = "dictation-transfer"
	input.Evaluation.PrimaryMetric = "word_error_rate"
	input.Evaluation.Guardrails = nil
	src, plan, result := filepath.Join(dir, "input.json"), filepath.Join(dir, "plan.json"), filepath.Join(dir, "result.json")
	writeTestJSON(t, src, input)
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	if err := runPlansCreate(deps, []string{"--input", src, "--out", plan}); err != nil {
		t.Fatal(err)
	}
	ev := testEvaluation(plan)
	ev.BaseMetrics = map[string]float64{"word_error_rate": .58}
	ev.CandidateMetrics = map[string]float64{"word_error_rate": .47}
	args := []string{"--plan", plan, "--result", result, "--json"}
	check := func(pass bool, reasons int) {
		t.Helper()
		writeTestJSON(t, result, ev)
		out.Reset()
		if err := runEvaluationGate(deps, args); err != nil {
			t.Fatal(err)
		}
		var d modelvariant.GateDecision
		if err := json.Unmarshal(out.Bytes(), &d); err != nil || d.Pass != pass || len(d.Reasons) != reasons {
			t.Fatalf("gate %s, err %v", out.String(), err)
		}
	}
	check(false, 3)
	for name, base := range map[string]float64{"word_error_rate.ordinary": .17, "word_error_rate.whisper": .84, "false_insertion_rate.background": 1} {
		ev.BaseMetrics[name] = base
		ev.CandidateMetrics[name] = base
	}
	// All raw decoders emitted text on all 26 no-target controls.
	check(false, 1)
	ev.CandidateMetrics["false_insertion_rate.background"] = 1. / 26
	check(false, 1)
	ev.CandidateMetrics["false_insertion_rate.background"] = 1e-12
	check(false, 1)
	ev.CandidateMetrics["false_insertion_rate.background"] = -.01
	check(false, 1)
	ev.CandidateMetrics["false_insertion_rate.background"] = 0
	check(true, 0)
	ev.CandidateMetrics["word_error_rate.whisper"] = .87
	check(false, 1)
	override := filepath.Join(dir, "policy.json")
	for _, replacement := range []any{nil, map[string]float64{"false_insertion_rate.background": .1}} {
		writeTestJSON(t, override, map[string]any{"speech_rate_ceilings": replacement})
		if err := runEvaluationGate(deps, append(args, "--policy", override)); err == nil || !strings.Contains(err.Error(), "false_insertion_rate.background") {
			t.Fatalf("expected removed or relaxed ceiling to be refused, got %v", err)
		}
	}
	writeTestJSON(t, override, map[string]any{"guardrails": map[string]float64{"word_error_rate.whisper": .1}})
	if err := runEvaluationGate(deps, append(args, "--policy", override)); err == nil || !strings.Contains(err.Error(), "word_error_rate.whisper") {
		t.Fatalf("expected weakened policy to be refused, got %v", err)
	}
}
