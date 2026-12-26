package policy

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
)

func TestShadowBudgetCalculatesExactZeroMissPlan(t *testing.T) {
	var out bytes.Buffer
	budget, err := shadowBudget(0.01, 0.95, 1, 1, 60)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeBudget(&out, budget, true); err != nil {
		t.Fatal(err)
	}
	var data ShadowBudget
	if err := json.Unmarshal(out.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data.Observed != nil {
		t.Fatalf("plan-only budget unexpectedly contains observed counts: %+v", data.Observed)
	}
	if data.ZeroMissPairsPerCohort != 299 || data.IllustrativeUpperMissRate == nil ||
		math.Abs(*data.IllustrativeUpperMissRate-0.04870291331) > 1e-9 {
		t.Fatalf("unexpected fixed-look budget: %+v", data)
	}
}

func TestShadowBudgetChargesEveryCohortAndDecisionLook(t *testing.T) {
	data, err := shadowBudget(0.01, 0.95, 4, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := float64(data.ZeroMissPairsPerCohort)
	if 12*math.Pow(0.99, n) > 0.05 || 12*math.Pow(0.99, n-1) <= 0.05 {
		t.Fatalf("not a minimal familywise budget: %+v", data)
	}
	if _, err := shadowBudget(math.NaN(), 0.95, 1, 1, 0); err == nil {
		t.Fatal("nonfinite miss limit accepted")
	}
}

func TestObservedMissBoundsAgreeWithBetaQuantiles(t *testing.T) {
	// Clopper–Pearson upper limits cross-checked with the inverse beta CDF.
	cases := []struct {
		n, k        int64
		confidence  float64
		cohorts     int
		looks       int
		expected    float64
		withinLimit bool
	}{
		{60, 1, 0.95, 1, 1, 0.07663999493450441, false},
		{100, 5, 0.95, 1, 1, 0.1022533776432745, false},
		{299, 0, 0.95, 1, 1, 0.009969146792899267, true},
		{1000, 1, 0.95, 4, 3, 0.007611363556276752, true},
		{1000, 999, 0.95, 1, 1, 0.999948708021091, false},
		{25, 25, 0.95, 1, 1, 1, false},
	}
	for _, tc := range cases {
		budget, err := shadowBudget(0.01, tc.confidence, tc.cohorts, tc.looks, 0)
		if err != nil {
			t.Fatal(err)
		}
		bound, err := calculateMissBound(budget, tc.n, tc.k)
		if err != nil || math.Abs(bound.UpperMissRate-tc.expected) > 1e-12 || bound.WithinLimit != tc.withinLimit || bound.EvidenceStatus != missBoundEvidenceStatus {
			t.Errorf("%d/%d: got %+v and %v, expected %.15f", tc.k, tc.n, bound, err, tc.expected)
		}
	}
	budget, err := shadowBudget(0.01, 0.95, 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, counts := range [][2]int64{{0, 0}, {4, 5}, {20, -1}} {
		if _, err := calculateMissBound(budget, counts[0], counts[1]); err == nil {
			t.Errorf("accepted invalid counts: %v", counts)
		}
	}
}

func TestObservedBudgetMarksCountsAsUnverifiedEvidence(t *testing.T) {
	budget, err := shadowBudget(0.01, 0.95, 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := calculateMissBound(budget, 299, 0)
	if err != nil {
		t.Fatal(err)
	}
	budget.Observed = &bound

	var jsonOutput bytes.Buffer
	if err := writeBudget(&jsonOutput, budget, true); err != nil {
		t.Fatal(err)
	}
	var decoded ShadowBudget
	if err := json.Unmarshal(jsonOutput.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Observed == nil || decoded.Observed.EvidenceStatus != missBoundEvidenceStatus || !decoded.Observed.WithinLimit {
		t.Fatalf("JSON must distinguish a passing count calculation from qualified evidence: %+v", decoded.Observed)
	}

	var textOutput bytes.Buffer
	if err := writeBudget(&textOutput, budget, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(textOutput.Bytes(), []byte("counts are not verified against run receipts")) {
		t.Fatalf("human output omitted the evidence limitation: %s", textOutput.String())
	}
}
