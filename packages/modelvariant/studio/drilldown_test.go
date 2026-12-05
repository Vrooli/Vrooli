package studio

import (
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/experiment"
)

// [REQ:MS-DRILLDOWN-001]
func TestBuildDrilldownAlignsCasesAcrossArms(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	comparison := experiment.Comparison{
		Schema: experiment.ComparisonSchema, ExperimentID: "exp-1", GeneratedAt: now,
		PrimaryMetric: "pass_rate", Ranking: []string{"job-lora", "job-abliterate"},
		Winner: "job-lora", Digest: strings.Repeat("a", 64),
		Reasons: []string{"job-abliterate: primary metric improved by 0.01"},
		Arms: []experiment.ArmResult{
			{
				JobID: "job-lora", ArmID: "lora", Recipe: "lora-sft", State: modelvariant.StateQualified,
				Eligible: true, Metrics: map[string]float64{"pass_rate": 0.8},
				Cases: []modelvariant.CaseResult{
					{CaseID: "b-case", Passed: true, BasePassed: true, BaseOutput: "base b", CandidateOutput: "lora b"},
					{CaseID: "a-case", Passed: false, BasePassed: true, BaseOutput: "base a", CandidateOutput: "lora a"},
				},
			},
			{
				JobID: "job-abliterate", ArmID: "abliterate", Recipe: "abliterate-noslop", State: modelvariant.StateEvaluated,
				Eligible: false, Metrics: map[string]float64{"pass_rate": 0.6},
				Cases: []modelvariant.CaseResult{
					{CaseID: "a-case", Passed: true, BasePassed: true, BaseOutput: "base a", CandidateOutput: "abliterate a"},
					{CaseID: "c-case", Passed: true, BasePassed: true, BaseOutput: "base c", CandidateOutput: "abliterate c"},
				},
			},
		},
	}
	drilldown := BuildDrilldown(comparison)
	if drilldown.Schema != DrilldownSchema || drilldown.ExperimentID != "exp-1" || drilldown.PrimaryMetric != "pass_rate" {
		t.Fatalf("drilldown = %+v", drilldown)
	}
	if len(drilldown.Arms) != 2 || drilldown.Arms[0].JobID != "job-lora" {
		t.Fatalf("arm order was not preserved: %+v", drilldown.Arms)
	}
	if len(drilldown.Cases) != 3 {
		t.Fatalf("cases = %+v", drilldown.Cases)
	}
	if drilldown.Cases[0].CaseID != "a-case" || drilldown.Cases[1].CaseID != "b-case" || drilldown.Cases[2].CaseID != "c-case" {
		t.Fatalf("cases are not sorted: %+v", drilldown.Cases)
	}
	first := drilldown.Cases[0]
	if first.BaseOutput != "base a" || len(first.Arms) != 2 {
		t.Fatalf("first case = %+v", first)
	}
	if first.Arms[0].ArmID != "abliterate" || first.Arms[1].ArmID != "lora" {
		t.Fatalf("case arms are not sorted: %+v", first.Arms)
	}
	if first.Arms[1].CandidateOutput != "lora a" || first.Arms[0].CandidateOutput != "abliterate a" {
		t.Fatalf("candidate outputs = %+v", first.Arms)
	}
	if len(drilldown.Reasons) != 1 || !strings.Contains(drilldown.Reasons[0], "job-abliterate") {
		t.Fatalf("reasons = %+v", drilldown.Reasons)
	}
}

func TestBoundedOutputIsRunSafe(t *testing.T) {
	short := modelvariant.BoundedOutput("hello")
	if short != "hello" {
		t.Fatalf("short output = %q", short)
	}
	long := modelvariant.BoundedOutput(strings.Repeat("界", modelvariant.MaxCaseOutputBytes))
	if len(long) > modelvariant.MaxCaseOutputBytes+32 {
		t.Fatalf("bounded output grew to %d bytes", len(long))
	}
	if !strings.HasSuffix(long, "[truncated]") {
		t.Fatalf("bounded output has no marker: %q", long[len(long)-20:])
	}
	for _, r := range long {
		if r == '\uFFFD' {
			t.Fatal("bounded output split a multi-byte character")
		}
	}
}
