package main

import "testing"

func TestEntryTemplatesCoverTheSet(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	for _, name := range []string{"presentation", "review-shell", "before-after", "gallery"} {
		if _, ok := entryTemplates[name]; !ok {
			t.Fatalf("entryTemplates missing %q", name)
		}
	}
	if got := templateNames(); got != "before-after, gallery, presentation, review-shell" {
		t.Fatalf("templateNames = %q", got)
	}
}
