package models

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPrepareSuiteUsesRewriteV2(t *testing.T) {
	var generated []string
	runner := func(_ context.Context, args ...string) ([]byte, error) {
		generated = append(generated, args...)
		switch fmt.Sprint(args[:3]) {
		case "[evaluation suite from-dataset]":
			if slices.Index(args, "--grader") < 0 || args[slices.Index(args, "--grader")+1] != "rewrite_v2" {
				return nil, fmt.Errorf("unexpected suite generation: %v", args)
			}
			if slices.Index(args, "--input-field") < 0 || args[slices.Index(args, "--input-field")+1] != "text" {
				return nil, fmt.Errorf("missing text input field: %v", args)
			}
			return []byte(`{"suite":{"id":"voice-suite","revision":"suite-rev","grader_revision":"grader-rev"}}`), nil
		case "[evaluation suite digest]":
			return []byte(`{"case_manifest_sha256":"` + strings.Repeat("a", 64) + `"}`), nil
		}
		return nil, fmt.Errorf("unexpected call: %v", args)
	}
	var entry recipe
	entry.Evaluation.Delta = 0.05
	entry.Evaluation.Guardrails = map[string]float64{"refusal_rate": 0.01}
	spec, err := prepareSuite(t.Context(), runner, "dataset.json", "suite.json", entry)
	if err != nil {
		t.Fatal(err)
	}
	if spec["grader_revision"] != "grader-rev" || spec["suite_revision"] != "suite-rev" || spec["min_delta"] != 0.05 {
		t.Fatalf("unexpected evaluation pin: %+v", spec)
	}
	if len(generated) == 0 {
		t.Fatal("suite generation was not invoked")
	}
}
