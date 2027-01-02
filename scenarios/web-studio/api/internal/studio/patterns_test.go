package studio

import "testing"

func TestIndependentSignals(t *testing.T) {
	t.Log("[REQ:WS-P2-001]")
	row := findingRow{Title: " Missing   labels ", State: "open", WorkID: "a"}
	other := row
	other.WorkID = "b"
	other.Title = "missing labels"
	cloned := other
	cloned.CarriedFrom = "v1"
	resolved := other
	resolved.State = "resolved"
	different := other
	different.Skill = "other"
	rows := []findingRow{row, row, cloned, resolved, different}
	if len(recurring(rows, "")) != 0 {
		t.Fatal("counted revisions, unrelated owners or closed issues")
	}
	rows = append(rows, other)
	if p := recurring(rows, "b"); len(p) != 1 || len(p[0].Examples) != 2 || p[0].Examples[0].WorkID != "a" {
		t.Fatal(p)
	}
	if len(recurring(rows, "unrelated")) != 0 {
		t.Fatal("unrelated pattern in brief")
	}
}

func TestRecurringFollowsOpenBranches(t *testing.T) {
	a := findingRow{WorkID: "a", Label: "v1", ID: "check", Title: "Overflow", State: "open"}
	b := a
	b.WorkID = "b"
	fixed := b
	fixed.Label, fixed.CarriedFrom, fixed.State = "v2", "v1", "resolved"
	rows := []findingRow{a, b, fixed}
	if p := recurring(rows, ""); len(p) != 0 {
		t.Fatal(p)
	}
	fork := b
	fork.Label, fork.CarriedFrom = "other", "v1"
	if p := recurring(append(rows, fork), ""); len(p) != 1 || p[0].Examples[1].Label != "other" {
		t.Fatal(p)
	}
}
