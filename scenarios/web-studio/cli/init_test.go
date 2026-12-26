package main

import (
	"strings"
	"testing"
)

func TestEntryTemplatesCoverTheSet(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	for _, name := range []string{"presentation", "review-shell", "before-after", "gallery", "ux-decision", "option-compare", "section-review"} {
		if _, ok := entryTemplates[name]; !ok {
			t.Fatalf("entryTemplates missing %q", name)
		}
	}
	if got := templateNames(); got != "before-after, gallery, option-compare, presentation, review-shell, section-review, ux-decision" {
		t.Fatalf("templateNames = %q", got)
	}
}

// studioBlock returns the shared design-language CSS between the studio-base markers, or "".
func studioBlock(template string) string {
	const open, close = "/* studio-base v1", "/* /studio-base */"
	i := strings.Index(template, open)
	if i < 0 {
		return ""
	}
	j := strings.Index(template[i:], close)
	if j < 0 {
		return ""
	}
	return template[i : i+j+len(close)]
}

// TestEntryTemplatesShareStudioBase keeps the four entry templates on one house design
// language: every template must carry the exact same studio-base block, so a palette or
// radius change cannot drift template by template.
func TestEntryTemplatesShareStudioBase(t *testing.T) {
	var want string
	for _, name := range []string{"before-after", "gallery", "option-compare", "presentation", "review-shell", "section-review", "ux-decision"} {
		block := studioBlock(entryTemplates[name])
		if block == "" {
			t.Fatalf("%s is missing the studio-base block", name)
		}
		if want == "" {
			want = block
		} else if block != want {
			t.Fatalf("%s studio-base block differs from the shared one", name)
		}
	}
	if !strings.Contains(want, "--accent:") || !strings.Contains(want, "--font:Inter") {
		t.Fatalf("studio-base block does not declare the house tokens")
	}
}
