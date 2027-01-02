package dochealth

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedCLIHealthCheckTableMatchesRegistry(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "docs", "reference", "cli-commands.md")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read CLI reference: %v", err)
	}
	text := string(content)
	begin := "<!-- BEGIN GENERATED DOCHEALTH CHECKS -->"
	end := "<!-- END GENERATED DOCHEALTH CHECKS -->"
	start := strings.Index(text, begin)
	finish := strings.Index(text, end)
	if start < 0 || finish < 0 || finish <= start {
		t.Fatalf("generated check table markers are missing or out of order")
	}
	start += len(begin)
	got := strings.TrimSpace(text[start:finish])
	if want := CheckDocumentationTable(); got != want {
		t.Fatalf("generated docs check table is stale\n got: %s\nwant: %s", got, want)
	}
}

func TestNewSelection(t *testing.T) {
	if sel, err := newSelection(nil); err != nil || len(sel.enabled) != 0 {
		t.Fatalf("empty selection: sel=%#v err=%v", sel, err)
	}
	sel, err := newSelection([]string{"numbers", "content"})
	if err != nil {
		t.Fatalf("valid selection: %v", err)
	}
	if !sel.enabled[checkNumbers] || !sel.enabled[checkContent] || sel.enabled[checkLinks] {
		t.Fatalf("unexpected enabled set: %#v", sel.enabled)
	}
	if _, err := newSelection([]string{"bogus"}); err == nil {
		t.Fatal("expected error for unknown check")
	}
}

func TestSelectionRuns_ScopeGating(t *testing.T) {
	scenarioTgt := docTarget{isScenario: true}
	genericTgt := docTarget{isScenario: false}

	all := selection{}
	// Default selection: scenario checks gated by target scope.
	if !all.runs(checkStructure, scenarioTgt) {
		t.Fatal("structure should run on scenario target")
	}
	if all.runs(checkStructure, genericTgt) {
		t.Fatal("structure (scenario-scoped) must NOT run on generic target")
	}
	if all.runs(checkManifest, genericTgt) {
		t.Fatal("manifest (scenario-scoped) must NOT run on generic target")
	}
	if !all.runs(checkNumbers, genericTgt) {
		t.Fatal("numbers (generic) should run on generic target")
	}
	if !all.runs(checkNumbers, scenarioTgt) {
		t.Fatal("numbers (generic) should run on scenario target")
	}

	// Explicit filter narrows to named checks (still scope-gated).
	only, _ := newSelection([]string{"numbers"})
	if only.runs(checkContent, scenarioTgt) {
		t.Fatal("content not selected; should not run")
	}
	if !only.runs(checkNumbers, scenarioTgt) {
		t.Fatal("numbers selected; should run")
	}
}

// TestDocHealth_GenericPath_NumbersOnly verifies a project-level path runs the
// generic number lint while skipping scenario-scoped structure/manifest checks.
func TestDocHealth_GenericPath_NumbersOnly(t *testing.T) {
	root := t.TempDir()
	scenarios := filepath.Join(root, "scenarios")
	if err := os.MkdirAll(scenarios, 0o755); err != nil {
		t.Fatal(err)
	}
	// Project-level docs path, OUTSIDE the scenarios root.
	writeTestFile(t, filepath.Join(root, "docs", "README.md"), "# Docs\n\nWe run four teams here.\n")

	svc, err := NewService(scenarios)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	res, err := svc.DocHealth(context.Background(), "", DocHealthOptions{Scope: "path", Path: filepath.Join(root, "docs")})
	if err != nil {
		t.Fatalf("DocHealth(generic path): %v", err)
	}
	if res.Counts.NumbersFlagged != 1 {
		t.Fatalf("expected 1 number flagged, got %d", res.Counts.NumbersFlagged)
	}
	if !hasFinding(res.ContentFindings, findingUnmarkedNumber) {
		t.Fatalf("expected unmarked_number finding, got %#v", res.ContentFindings)
	}
	// Scenario-scoped structural fields are not evaluated for a generic path.
	if res.ManifestStatus != "not-evaluated" {
		t.Fatalf("expected manifest not-evaluated for generic path, got %q", res.ManifestStatus)
	}
	if len(res.ManifestFindings) != 0 {
		t.Fatalf("manifest check should be skipped for generic path, got %#v", res.ManifestFindings)
	}
}

// TestDocHealth_ChecksFilter confirms --checks narrows the run.
func TestDocHealth_ChecksFilter(t *testing.T) {
	root := t.TempDir()
	scenarios := filepath.Join(root, "scenarios")
	scenarioDir := filepath.Join(scenarios, "demo")
	writeTestFile(t, filepath.Join(scenarioDir, "docs/README.md"), "# Demo\n\nWe run four teams.\n")

	svc, err := NewService(scenarios)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	res, err := svc.DocHealth(context.Background(), "demo", DocHealthOptions{Checks: []string{"numbers"}})
	if err != nil {
		t.Fatalf("DocHealth(checks=numbers): %v", err)
	}
	if res.Counts.NumbersFlagged != 1 {
		t.Fatalf("expected 1 number flagged, got %d", res.Counts.NumbersFlagged)
	}
	// Other checks did not run, so their counters stay zero.
	if res.Counts.FilesChecked != 0 {
		t.Fatalf("content check should be off (FilesChecked=%d)", res.Counts.FilesChecked)
	}
	if res.Counts.MarkedRefsFound != 0 || res.Counts.LocalLinks != 0 {
		t.Fatalf("refs/links checks should be off: %#v", res.Counts)
	}
}

func TestDocHealthKeepsSourceArtifactsDiscoverableButOutOfActiveContentLint(t *testing.T) {
	root := t.TempDir()
	scenarios := filepath.Join(root, "scenarios")
	scenarioDir := filepath.Join(scenarios, "demo")
	writeTestFile(t, filepath.Join(scenarioDir, "docs", "internal", "active.md"),
		"# Active policy\n\nThe owner must preserve this receipt.\nThe owner must preserve this receipt.\n")
	archivePath := filepath.Join(scenarioDir, "docs", "internal", "delivery-reliability-research", "sources", "A233logs", "run-1", "bytes", "copy.md")
	writeTestFile(t, archivePath,
		"# Retained copy\n\nThis capture has 12 records.\nThe owner must preserve this receipt.\nThe owner must preserve this receipt.\n")

	svc, err := NewService(scenarios)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	res, err := svc.DocHealth(context.Background(), "demo", DocHealthOptions{Checks: []string{"numbers", "assertions"}})
	if err != nil {
		t.Fatalf("DocHealth: %v", err)
	}
	if res.TotalDocs != 2 {
		t.Fatalf("retained source artifact disappeared from discovered corpus: TotalDocs=%d", res.TotalDocs)
	}
	if res.Counts.NumbersFlagged != 0 {
		t.Fatalf("number lint should not interpret captured data as active prose: %#v", res.ContentFindings)
	}
	if len(res.ContentFindings) != 1 || res.ContentFindings[0].Code != "duplicate_assertion" || res.ContentFindings[0].Path != "docs/internal/active.md" {
		t.Fatalf("only active policy text should participate in normative assertions: %+v", res.ContentFindings)
	}
}

func TestDocHealthUsesExplicitHistoricalManifestStatusForPolicyLintOnly(t *testing.T) {
	root := t.TempDir()
	scenarios := filepath.Join(root, "scenarios")
	scenarioDir := filepath.Join(scenarios, "demo")
	manifest := `{
  "version":"2.0.0",
  "contract":{"kind":"scenario-docs","schema":"scenario-docs-manifest/v2","maturityValues":["active"],"stages":["implemented"]},
  "sections":[{"id":"reference","title":"Reference","documents":[
    {"path":"reference/immutable.md","docType":"immutable-source","title":"Immutable source","maturity":"active","requiredBy":["implemented"],"completion":"optional","knowledgeStatus":"historical"}
  ]}]
}`
	writeTestFile(t, filepath.Join(scenarioDir, "docs", "manifest.json"), manifest)
	writeTestFile(t, filepath.Join(scenarioDir, "docs", "internal", "active.md"),
		"# Active policy\n\nThe owner must preserve this receipt.\nThe owner must preserve this receipt.\nThis applies to 10 records.\n")
	writeTestFile(t, filepath.Join(scenarioDir, "docs", "reference", "immutable.md"),
		"# Immutable historical source\n\nThe owner must preserve this receipt.\nThe owner must preserve this receipt.\nThis describes 12 records.\n\n[Active policy](../internal/active.md)\n")

	svc, err := NewService(scenarios)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	res, err := svc.DocHealth(context.Background(), "demo", DocHealthOptions{Checks: []string{"numbers", "assertions", "links"}})
	if err != nil {
		t.Fatalf("DocHealth: %v", err)
	}
	if res.TotalDocs != 2 {
		t.Fatalf("historical source disappeared from discovery: TotalDocs=%d", res.TotalDocs)
	}
	if res.Counts.NumbersFlagged != 1 {
		t.Fatalf("historical counts should not be linted, while active counts still are: %#v", res.ContentFindings)
	}
	if len(res.ContentFindings) != 2 {
		t.Fatalf("expected active number and duplicate-assertion findings only, got %+v", res.ContentFindings)
	}
	for _, finding := range res.ContentFindings {
		if !strings.HasSuffix(filepath.ToSlash(finding.Path), "docs/internal/active.md") {
			t.Fatalf("historical source entered normative policy lint: %+v", finding)
		}
	}
	if res.Counts.LocalLinks != 1 || res.Counts.BrokenLinks != 0 {
		t.Fatalf("historical source links must still be validated: counts=%+v findings=%+v", res.Counts, res.ContentFindings)
	}
}
