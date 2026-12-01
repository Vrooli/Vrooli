package nutrition

import (
	"testing"

	"nutrition-planner/internal/decimalx"
)

func d(t *testing.T, value string) decimalx.Decimal {
	t.Helper()
	v, err := decimalx.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAggregateScalesExactAndPreservesUnknown(t *testing.T) {
	result, err := Aggregate("protein", []Contribution{
		{NutrientID: "protein", Amount: d(t, "83"), Basis: d(t, "2"), Quantity: d(t, "1"), Unit: "serving", BasisUnit: "serving", Source: "recipe"},
		{NutrientID: "protein", Amount: decimalx.Unknown, Basis: d(t, "1"), Quantity: d(t, "1"), Unit: "serving", BasisUnit: "serving", Source: "unknown sauce"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Known.String() != "41.5" || result.Complete || len(result.Unresolved) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

// [REQ:NUT-004]
func TestEvaluateUnknownRules(t *testing.T) {
	partial := Result{NutrientID: "energy", Known: d(t, "400"), Complete: false}
	if got := Evaluate(partial, Target{NutrientID: "energy", Lower: d(t, "300"), Upper: d(t, "600")}); got.Status != Unknown {
		t.Fatalf("partial range status = %s", got.Status)
	}
	if got := Evaluate(partial, Target{NutrientID: "energy", Lower: decimalx.Unknown, Upper: d(t, "300")}); got.Status != Fail {
		t.Fatalf("known upper-bound violation status = %s", got.Status)
	}
	if got := Evaluate(partial, Target{NutrientID: "energy", Lower: d(t, "500"), Upper: decimalx.Unknown}); got.Status != Unknown {
		t.Fatalf("unresolved lower-bound status = %s", got.Status)
	}
}

func TestEvaluateKnownMinimumDoesNotCompletePartialEvidence(t *testing.T) {
	target := Target{NutrientID: "protein", Lower: d(t, "40"), Upper: decimalx.Unknown}
	partial := Result{NutrientID: "protein", Known: d(t, "40.5")}
	if got := Evaluate(partial, target); got.Status != Pass {
		t.Fatalf("known minimum: %#v", got)
	}
	target.Upper = d(t, "50")
	if got := Evaluate(partial, target); got.Status != Unknown {
		t.Fatalf("unresolved range: %#v", got)
	}
	partial.NutrientID, target.NutrientID, target.Upper = "signed_measure", "signed_measure", decimalx.Unknown
	if got := Evaluate(partial, target); got.Status != Unknown {
		t.Fatalf("unverified nonnegative quantities: %#v", got)
	}
}

func TestAggregateScopeDistinguishesMissingEvidenceFromMeasuredZero(t *testing.T) {
	target := Target{NutrientID: "vitamin_b12", Lower: d(t, "0"), Upper: decimalx.Unknown}
	intakes := []Intake{{NutrientID: target.NutrientID, Planned: decimalx.Unknown}}
	missing, err := AggregateScope(target.NutrientID, "planned_day", intakes)
	if err != nil || !missing.Known.IsUnknown() || missing.Complete || Evaluate(missing, target).Status != Unknown {
		t.Fatalf("missing evidence = %#v, %v", missing, err)
	}
	intakes[0].Planned = d(t, "0")
	zero, err := AggregateScope(target.NutrientID, "planned_day", intakes)
	if err != nil || !zero.Known.IsZero() || !zero.Complete || Evaluate(zero, target).Status != Pass {
		t.Fatalf("measured zero = %#v, %v", zero, err)
	}
}

// [REQ:NUT-003]
func TestEvaluateCompleteRange(t *testing.T) {
	result := Result{NutrientID: "protein", Known: d(t, "41.5"), Complete: true}
	got := Evaluate(result, Target{NutrientID: "protein", Lower: d(t, "40"), Upper: d(t, "50")})
	if got.Status != Pass {
		t.Fatalf("status = %s, reason = %s", got.Status, got.Reason)
	}
}

func TestAggregateScopeUsesActualInsteadOfPlanAndKeepsPastUnknown(t *testing.T) {
	planned, _ := decimalx.Parse("50")
	actual, _ := decimalx.Parse("40")
	result, err := AggregateScope("protein", "expected_day", []Intake{
		{Date: "2026-09-18", NutrientID: "protein", Planned: planned, Actual: actual, Recorded: true, Past: true},
		{Date: "2026-09-17", NutrientID: "protein", Planned: planned, Actual: decimalx.Unknown, Past: true},
		{Date: "2026-09-19", NutrientID: "protein", Planned: planned, Actual: decimalx.Unknown},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Known.String() != "90" || result.Complete || len(result.Unresolved) != 1 {
		t.Fatalf("expected actual 40 + future plan 50 and one unresolved past intake, got %+v", result)
	}
}
