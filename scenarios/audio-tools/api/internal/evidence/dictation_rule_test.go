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

func TestSelectionRuleRejectsMissingGatesAndInvalidDictationMetrics(t *testing.T) {
	for name, mutate := range map[string]func(*SelectionRule){
		"tiny cohort":      func(r *SelectionRule) { r.Dictation.MinComparisons = 1 },
		"no expiry":        func(r *SelectionRule) { r.Dictation.MaxAgeDays = 0 },
		"missing floor":    func(r *SelectionRule) { r.Eligibility = r.Eligibility[:2] },
		"unknown metric":   func(r *SelectionRule) { r.Ranking["dictate"][2].Metric = "magical_quality" },
		"reversed latency": func(r *SelectionRule) { r.Ranking["dictate"][2].Direction = "desc" },
	} {
		t.Run(name, func(t *testing.T) {
			rule := DefaultRule()
			mutate(&rule)
			if rule.SHA256() == RuleSHA256() {
				t.Fatal("mutation retained the embedded rule identity")
			}
			raw, err := json.Marshal(rule)
			if err != nil || VerifyRuleBytes(raw) == nil {
				t.Fatalf("invalid policy accepted: %s", raw)
			}
		})
	}
}

func TestSelectionReadsLatestInstantAcrossTimezones(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	c, err := store.UpsertCase(t.Context(), Case{Job: JobDictate, CaseKey: "conditional"})
	if err != nil {
		t.Fatal(err)
	}
	for i, at := range []string{
		"2026-12-28T05:00:00Z",
		"2026-12-28T00:00:01.000000002-05:00",
		"2026-12-28T00:00:01.000000001-05:00",
		"2026-12-28T00:00:01.000000002-05:00",
	} {
		id := []string{"z", "y", "x", "w"}[i]
		_, err := store.InsertTake(t.Context(), Take{Job: c.Job, CaseID: c.ID, ID: id, RouteID: "test", Platform: "linux/amd64", Condition: "cpu", ProducerRef: id, CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		candidates, err := store.RouteEvidence(t.Context(), c.Job, "linux/amd64", "cpu")
		if err != nil {
			t.Fatal(err)
		}
		if got, want := candidates[0].Takes[0].Take.ID, []string{"z", "y", "y", "w"}[i]; got != want {
			t.Fatalf("selected stale take %s instead of %s", got, want)
		}
	}
}
