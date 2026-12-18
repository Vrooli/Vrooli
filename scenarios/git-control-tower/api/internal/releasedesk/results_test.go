package releasedesk

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestAreaSummaryValidation(t *testing.T) {
	task := Task{Kind: "area", SourceIDs: []string{"S1", "S2"}}
	cases := []struct {
		name, text, code string
	}{
		{"missing element", "Sure! Here you go.", "missing_result"},
		{"uncited claim", `<gct_release_area><tagline>T</tagline><claim sources="S1">ok</claim><claim>no source</claim></gct_release_area>`, "uncited_claims"},
		{"unknown source", `<gct_release_area><tagline>T</tagline><claim sources="S9">x</claim></gct_release_area>`, "unknown_source"},
		{"no claims", `<gct_release_area><tagline>T</tagline></gct_release_area>`, "invalid_result"},
		{"two results", `<gct_release_area></gct_release_area><gct_release_area></gct_release_area>`, "invalid_result"},
		{"malformed", `<gct_release_area><tagline>T</claim></gct_release_area>`, "invalid_result"},
	}
	for _, tc := range cases {
		_, err := ValidateAreaSummary(task, tc.text)
		var re ResultError
		if !errors.As(err, &re) || re.Code != tc.code {
			t.Errorf("%s: err = %v, want code %s", tc.name, err, tc.code)
		}
	}
	got, err := ValidateAreaSummary(task, `prefix <gct_release_area><tagline> Adds  a desk. </tagline><claim sources="S1, S2 S1">Adds it.</claim></gct_release_area>`)
	if err != nil || got.Tagline != "Adds a desk." || strings.Join(got.Claims[0].Sources, ",") != "S1,S2" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestThemeAndDraftValidation(t *testing.T) {
	keys := []string{"a", "b", "c"}
	if _, err := ValidateThemes(Task{AreaKeys: keys}, `<gct_release_themes><theme name="X"><area>zzz</area></theme></gct_release_themes>`); err == nil {
		t.Error("unknown area accepted")
	}
	if _, err := ValidateThemes(Task{AreaKeys: keys}, `<gct_release_themes><theme name="1"/><theme name="2"/><theme name="3"/><theme name="4"/></gct_release_themes>`); err == nil {
		t.Error("more themes than areas accepted")
	}
	many := make([]string, 30)
	for i := range many {
		many[i] = string(rune('a'+i%26)) + strings.Repeat("x", i/26)
	}
	if _, err := ValidateThemes(Task{AreaKeys: many}, `<gct_release_themes><theme name="only"/></gct_release_themes>`); err == nil {
		t.Error("one theme accepted for a large release (8–12 expected)")
	}
	packet, _ := json.Marshal(map[string]any{"themes": []map[string]string{{"id": "t1"}, {"id": "t2"}}})
	task := Task{Kind: "draft", AreaKeys: keys, SourceIDs: []string{"a", "a#1", "b"}, Packet: packet}
	full := `<gct_release_draft><title>T</title><overview sources="a">O</overview>
<section theme="t1" heading="One"><p sources="a#1">P</p></section><section theme="t2" heading="Two"><bullet label="L:" sources="b">B</bullet></section></gct_release_draft>`
	d, err := ValidateDraft(task, full)
	if err != nil || len(d.Sections) != 3 || d.Sections[2].Blocks[0].Label != "L" {
		t.Fatalf("draft = %+v, %v", d, err)
	}
	for _, replacement := range []string{`sources="a#999"`, `sources=""`} {
		if _, err := ValidateDraft(task, strings.Replace(full, `sources="a#1"`, replacement, 1)); err == nil {
			t.Errorf("accepted invalid citation %s", replacement)
		}
	}
	if _, err := ValidateDraft(task, strings.Replace(full, `theme="t2"`, `theme="t9"`, 1)); err == nil {
		t.Error("unknown theme accepted")
	}
	if _, err := ValidateDraft(task, strings.Replace(full, `sources="b"`, `sources="secret#1"`, 1)); err == nil {
		t.Error("citation of an area outside the release accepted")
	}
	if _, err := ValidateDraft(task, strings.Replace(full, `<section theme="t2" heading="Two"><bullet label="L:" sources="b">B</bullet></section>`, "", 1)); err == nil {
		t.Error("draft missing a theme accepted")
	}
}

func TestPrivacyRulesFlagPrivateDetailsAndSparePublicText(t *testing.T) {
	draft := &Draft{Title: "Vrooli v3.3.0: release", Sections: []Section{{ID: "s", Kind: "theme", Heading: "H", Markdown: strings.Join([]string{
		"See programme-four-20261110 and run-0123456789abcdef.",
		"It earns $1.2k per month and our MRR grew.",
		"Per the private roadmap and the restart packet.",
		"Thanks to my partner; mail me at someone@example.com.",
		"Logs live in ~/.vrooli/logs and /home/alex/notes.",
		"Record 3f2504e0-4f89-11d3-9a0c-0305e82c3301.",
		"Reports token [redacted] from local records.",
	}, " "), Blocks: []Block{{Text: "Uncited sentence."}}}}}
	findings := ScanPrivacy(draft, []PrivateTerm{{Category: "partner", Text: "Alexandra"}})
	cats := map[string]int{}
	for _, f := range findings {
		cats[f.Category]++
	}
	for _, c := range []string{"internal_id", "money", "private_plan", "partner", "contact", "local_path", "unsourced", "redaction"} {
		if cats[c] == 0 {
			t.Errorf("no %s finding in %v", c, cats)
		}
	}
	clean := &Draft{Title: "Vrooli v3.3.0: Release Desk", Sections: []Section{{ID: "s", Kind: "overview", Heading: "Overview", Markdown: "This release adds 67 scenarios across 2,370 commits. Git Control Tower v3 drafts release notes with sources."}}}
	if f := ScanPrivacy(clean, nil); len(f) != 0 {
		t.Fatalf("public text flagged: %+v", f)
	}
	termed := &Draft{Sections: []Section{{ID: "s", Kind: "overview", Markdown: "Built with alexandra's help."}}}
	if f := ScanPrivacy(termed, []PrivateTerm{{Category: "partner", Text: "Alexandra"}}); len(f) != 1 || f[0].Category != "partner" {
		t.Fatalf("term findings = %+v", f)
	}
}

func TestPrivacyScansBeyondRepeatedMatches(t *testing.T) {
	draft := &Draft{Title: strings.Repeat("$10 ", 8) + "$900"}
	findings := ScanPrivacy(draft, nil)
	if len(findings) != 2 {
		t.Fatalf("expected both distinct amounts to require review, got %+v", findings)
	}
}

func TestMarkdownRoundTripKeepsEvidenceForUntouchedBlocks(t *testing.T) {
	blocks := []Block{{Kind: "paragraph", Text: "First paragraph.", Sources: []string{"a#1"}}, {Kind: "bullet", Label: "Fast", Text: "It is quick.", Sources: []string{"b#2"}}, {Kind: "bullet", Text: "Plain bullet.", Sources: []string{"c"}}}
	md := RenderBlocks(blocks)
	if md != "First paragraph.\n\n- **Fast:** It is quick.\n- Plain bullet." {
		t.Fatalf("rendered %q", md)
	}
	parsed, ok := ParseBlocks("s", strings.Replace(md, "Plain bullet.", "Changed bullet.", 1), blocks)
	if !ok || len(parsed) != 3 || parsed[1].Label != "Fast" || strings.Join(parsed[0].Sources, "") != "a#1" || len(parsed[2].Sources) != 0 {
		t.Fatalf("parsed %+v", parsed)
	}
}

func TestCompareURLAndVersionSuggestion(t *testing.T) {
	for remote, want := range map[string]string{
		"git@github.com:Vrooli/Vrooli.git":        "https://github.com/Vrooli/Vrooli/compare/master...agi?expand=1",
		"https://github.com/Vrooli/Vrooli":        "https://github.com/Vrooli/Vrooli/compare/master...agi?expand=1",
		"https://token@github.com/Vrooli/Vrooli/": "https://github.com/Vrooli/Vrooli/compare/master...agi?expand=1",
		"ssh://git@github.com/Vrooli/Vrooli.git":  "https://github.com/Vrooli/Vrooli/compare/master...agi?expand=1",
		"https://gitlab.com/x/y.git":              "",
	} {
		if got, _ := CompareURL(remote, "master", "agi"); got != want {
			t.Errorf("CompareURL(%s) = %s, want %s", remote, got, want)
		}
	}
	snap := &Snapshot{Base: Pin{Version: "v3.2.0"}, Totals: Totals{NewAreas: 67, ChangedAreas: 68, RemovedAreas: 26}}
	v, _, alt, altReason := SuggestVersion(snap)
	if v != "v3.3.0" || alt != "v4.0.0" || !strings.Contains(altReason, "26 areas were removed") {
		t.Fatalf("suggest = %s %s %s", v, alt, altReason)
	}
	for _, bad := range []string{"3.3.0", "v3.3", "v3.3.0-rc1", "v3.3.0/../x"} {
		if ValidVersion(bad) {
			t.Errorf("ValidVersion(%q) = true", bad)
		}
	}
}

func TestAreaRulesFromRepoContract(t *testing.T) {
	contract := []byte(`{"targets":{"kinds":{"scenario":{"roots":["scenarios/*"]},"tool":{"roots":["internal/tools/*"]},"docs":{"roots":["docs"]},"project":{"roots":["."]}}}}`)
	rules, ok := ParseAreaRules(contract)
	if !ok {
		t.Fatal("contract rules were not parsed")
	}
	r := NewResolver(rules, nil)
	for path, want := range map[string]string{
		"scenarios/gct/api/main.go":   "scenarios/gct",
		"internal/tools/lint/main.go": "internal/tools/lint",
		"docs/README.md":              "docs",
		"Makefile":                    ".",
		"cli/manifest.json":           "cli",
	} {
		if got := r.Resolve(path).Key; got != want {
			t.Errorf("Resolve(%s) = %s, want %s", path, got, want)
		}
	}
}
