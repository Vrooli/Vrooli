package evidence

import (
	"encoding/json"
	"testing"
)

func TestDictationRuleRequiresBothQualityDirections(t *testing.T) {
	for _, i := range []int{0, 1} {
		for _, remove := range []bool{true, false} {
			r := DefaultRule()
			c := r.Ranking[string(JobDictate)]
			if remove {
				c = append(c[:i], c[i+1:]...)
			} else if c[i].Direction == "asc" {
				c[i].Direction = "desc"
			} else {
				c[i].Direction = "asc"
			}
			r.Ranking[string(JobDictate)] = c
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if VerifyRuleBytes(raw) == nil {
				t.Fatalf("accepted mutated quality criterion %d remove=%v", i, remove)
			}
		}
	}
}

func TestFloorCoveragePerTake(t *testing.T) {
	rule := SelectionRule{Eligibility: []EligibilityRule{{Kind: "all_defect_floors_pass"}}}
	ev := RouteEvidence{DefectPassed: true, Takes: []TakeWithReadings{
		{Readings: []Reading{{Kind: "defect_floor", Passed: true}}},
		{Readings: []Reading{{Kind: "quality", Passed: true}}},
	}}
	if got := evaluateEligibility(rule, ChoiceRequest{}, ev); len(got) != 1 || got[0] != "defect_floor_unmeasured" {
		t.Fatalf("missing floor on second take: %v", got)
	}
}

func TestDuplicateCannotReplaceMissingMetric(t *testing.T) {
	r := Reading{Metric: "latency_ms"}
	if completeMetric([]TakeWithReadings{{Readings: []Reading{r, r}}, {}}, r.Metric) {
		t.Fatal("two readings on one take covered a missing measurement on another")
	}
}
