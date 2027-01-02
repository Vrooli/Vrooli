package portability

import (
	"encoding/json"
	"slices"
	"testing"
)

func workItemsCollection(t *testing.T) collection {
	t.Helper()
	index := slices.IndexFunc(catalog, func(c collection) bool { return c.name == "work_items" })
	if index < 0 {
		t.Fatal("work_items is not in the catalog")
	}
	return catalog[index]
}

func legacyWorkItem() record {
	return record{"id": "w1", "title": "Draft", "description": "", "remaining_minutes": json.Number("30"),
		"original_estimate_minutes": json.Number("30"), "status": "open", "completed_at": "", "snoozed_until": "",
		"source_label": "", "created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:00Z"}
}

// A backup written before kind, due date, goal, triage and origin existed
// still restores; those fields take their empty defaults.
func TestOptionalFieldsRestoreFromOlderBackups(t *testing.T) {
	table := workItemsCollection(t)
	row := legacyWorkItem()
	if !normalizeFields(table, row) {
		t.Fatal("a pre-redesign work item must restore")
	}
	for _, name := range []string{"kind", "due_date", "goal_id", "triage_decision", "origin_ref"} {
		if row[name] != "" {
			t.Fatalf("%s restored as %#v", name, row[name])
		}
	}
	current := legacyWorkItem()
	current["kind"], current["goal_id"] = "deep", "g1"
	if !normalizeFields(table, current) || current["kind"] != "deep" || current["due_date"] != "" {
		t.Fatalf("current row normalized to %#v", current)
	}
	unknown := legacyWorkItem()
	unknown["revision"] = json.Number("3")
	if normalizeFields(table, unknown) {
		t.Fatal("fields outside the catalog stay rejected")
	}
	missing := legacyWorkItem()
	delete(missing, "title")
	if normalizeFields(table, missing) {
		t.Fatal("required fields stay required")
	}
}
