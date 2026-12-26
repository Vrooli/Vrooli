package aisearch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pkg "github.com/vrooli/ai-go/search"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// buildFixtureRepo lays out a small repo with a 1.2.0 root manifest and a v2
// scenario manifest, plus an un-manifested scenario, a non-markdown referenced
// artifact, and a pruned node_modules manifest.
func buildFixtureRepo(t *testing.T) (repoRoot, scenariosRoot string) {
	t.Helper()
	repoRoot = t.TempDir()
	scenariosRoot = filepath.Join(repoRoot, "scenarios")

	// Root project manifest (older 1.2.0 nav schema: no contract/docType).
	writeFile(t, filepath.Join(repoRoot, "docs", "manifest.json"), `{
      "version": "1.2.0",
      "title": "Vrooli Documentation",
      "sections": [
        {"id": "start", "title": "Getting Started", "documents": [
          {"path": "QUICKSTART.md", "title": "Quick Start", "description": "Set up the platform", "audience": ["users"]},
          {"path": "concepts/ARCH.md", "title": "Architecture"}
        ]}
      ]
    }`)
	writeFile(t, filepath.Join(repoRoot, "docs", "QUICKSTART.md"), "# Quick Start\n\nGet going fast.")
	writeFile(t, filepath.Join(repoRoot, "docs", "concepts", "ARCH.md"), "# Architecture\n\nHow it fits together.")

	// Scenario foo: v2 manifest referencing ../README.md, a guide, and a
	// non-markdown schema.
	writeFile(t, filepath.Join(scenariosRoot, "foo", "docs", "manifest.json"), `{
      "version": "2.0.0",
      "contract": {"kind": "scenario-docs", "schema": "scenario-docs-manifest/v2", "maturityValues": ["active"], "stages": ["generated"]},
      "sections": [
        {"id": "g", "title": "Getting Started", "documents": [
          {"path": "../README.md", "docType": "readme", "title": "README", "description": "Top-level summary", "audience": ["users","agents"], "canonicalFor": ["entrypoint"], "maturity": "active", "requiredBy": ["generated"], "completion": "required"},
          {"path": "guides/SETUP.md", "docType": "guide", "title": "Setup", "maturity": "active", "requiredBy": ["generated"], "completion": "required"},
          {"path": "schema.json", "docType": "reference", "title": "Schema", "maturity": "active", "requiredBy": ["generated"], "completion": "required"}
        ]}
      ]
    }`)
	writeFile(t, filepath.Join(scenariosRoot, "foo", "README.md"), "# Foo\n\nThe foo scenario.")
	writeFile(t, filepath.Join(scenariosRoot, "foo", "docs", "guides", "SETUP.md"), "# Setup\n\nHow to set up foo.")
	writeFile(t, filepath.Join(scenariosRoot, "foo", "docs", "schema.json"), `{"not":"prose"}`)

	// An un-manifested doc under foo/docs: the filesystem sweep must index it
	// even though no manifest entry references it.
	writeFile(t, filepath.Join(scenariosRoot, "foo", "docs", "operations", "RUNBOOK.md"), "# Runbook\n\nOperate foo in production.")

	// An internal status tracker the sweep must NOT index (not documentation).
	writeFile(t, filepath.Join(scenariosRoot, "foo", "docs", "internal", "PROGRESS.md"), "# Progress\n\nWIP notes.")

	// Scenario bar: no manifest at all — supplement must still index its README.
	writeFile(t, filepath.Join(scenariosRoot, "bar", "README.md"), "# Bar\n\nThe bar scenario.")

	// A pruned directory that must never be discovered.
	writeFile(t, filepath.Join(scenariosRoot, "foo", "node_modules", "pkg", "docs", "manifest.json"), `{"sections":[]}`)

	return repoRoot, scenariosRoot
}

func containsStr(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}

func loadByID(docs []pkg.SourceDoc) map[string]pkg.SourceDoc {
	out := make(map[string]pkg.SourceDoc, len(docs))
	for _, d := range docs {
		out[d.ID] = d
	}
	return out
}

func TestDocSourceDiscoversManifestsAndSupplements(t *testing.T) {
	_, scenariosRoot := buildFixtureRepo(t)
	src, err := NewDocSource(scenariosRoot)
	if err != nil {
		t.Fatalf("NewDocSource: %v", err)
	}
	docs, err := src.LoadAll(context.Background())
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	byID := loadByID(docs)

	want := []string{
		"docs/QUICKSTART.md",
		"docs/concepts/ARCH.md",
		"scenarios/foo/README.md",
		"scenarios/foo/docs/guides/SETUP.md",
		"scenarios/bar/README.md",
	}
	for _, id := range want {
		if _, ok := byID[id]; !ok {
			t.Errorf("missing expected doc %q", id)
		}
	}

	// Non-markdown manifest artifacts are intentionally skipped.
	if _, ok := byID["scenarios/foo/docs/schema.json"]; ok {
		t.Error("non-markdown schema.json should be skipped")
	}
	// Pruned node_modules manifest must not contribute anything.
	for id := range byID {
		if filepath.Base(filepath.Dir(id)) == "node_modules" {
			t.Errorf("pruned dir leaked into index: %q", id)
		}
	}
}

func TestDocSourceExcludesCandidateWorktreesAndHiddenScenarioCheckouts(t *testing.T) {
	repoRoot, scenariosRoot := buildFixtureRepo(t)
	// Temporary worktree manifests may reference files removed during cleanup.
	// They are intentionally outside the corpus, as recorded by the Gate 0
	// scanner's explicit worktree exclusions.
	writeFile(t, filepath.Join(repoRoot, ".candidate-test", "scenarios", "broken", "docs", "manifest.json"), `{"sections":[{"documents":[{"path":"deleted.md"}]}]}`)
	writeFile(t, filepath.Join(scenariosRoot, ".scratch-checkout", "docs", "manifest.json"), `{"sections":[{"documents":[{"path":"deleted.md"}]}]}`)
	src, err := NewDocSource(scenariosRoot)
	if err != nil {
		t.Fatal(err)
	}
	docs, err := src.LoadAll(context.Background())
	if err != nil {
		t.Fatalf("LoadAll() should apply explicit worktree exclusions: %v", err)
	}
	for _, doc := range docs {
		if strings.Contains(doc.ID, ".candidate-test") || strings.Contains(doc.ID, ".scratch-checkout") {
			t.Errorf("temporary checkout leaked into documentation corpus: %q", doc.ID)
		}
	}
}

func TestDocSourceFailsClosedOnManifestAndSourceReadErrors(t *testing.T) {
	t.Run("malformed manifest", func(t *testing.T) {
		_, scenariosRoot := buildFixtureRepo(t)
		writeFile(t, filepath.Join(scenariosRoot, "foo", "docs", "manifest.json"), `{not json`)
		src, _ := NewDocSource(scenariosRoot)
		if docs, err := src.LoadAll(context.Background()); err == nil || docs != nil {
			t.Fatalf("LoadAll returned partial corpus after malformed manifest: docs=%d err=%v", len(docs), err)
		}
	})

	t.Run("missing manifest document", func(t *testing.T) {
		repo := t.TempDir()
		scenariosRoot := filepath.Join(repo, "scenarios")
		if err := os.MkdirAll(scenariosRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(repo, "docs", "manifest.json"), `{"sections":[{"documents":[{"path":"missing.md"}]}]}`)
		src, err := NewDocSource(scenariosRoot)
		if err != nil {
			t.Fatal(err)
		}
		if docs, err := src.LoadAll(context.Background()); err == nil || docs != nil {
			t.Fatalf("LoadAll returned partial corpus for missing manifest source: docs=%d err=%v", len(docs), err)
		}
	})

	t.Run("manifest declared absences are recorded", func(t *testing.T) {
		repo := t.TempDir()
		scenariosRoot := filepath.Join(repo, "scenarios")
		if err := os.MkdirAll(scenariosRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(repo, "docs", "manifest.json"), `{
		  "sections": [{"documents": [
		    {"path":"old.md", "maturity":"retired"},
		    {"path":"planned.md", "maturity":"deferred"},
		    {"path":"absent.md", "maturity":"missing"},
		    {"path":"n/a.md", "maturity":"not-applicable"}
		  ]}]
		}`)
		src, err := NewDocSource(scenariosRoot)
		if err != nil {
			t.Fatal(err)
		}
		docs, exclusions, err := src.LoadSnapshot(context.Background())
		if err != nil {
			t.Fatalf("LoadSnapshot: %v", err)
		}
		if len(docs) != 0 {
			t.Fatalf("documents = %d, want none", len(docs))
		}
		if len(exclusions) != 4 {
			t.Fatalf("exclusions = %#v, want four declared absences", exclusions)
		}
		for i := 1; i < len(exclusions); i++ {
			if exclusions[i-1].Path > exclusions[i].Path {
				t.Fatalf("exclusions are not sorted: %#v", exclusions)
			}
		}
		for _, exclusion := range exclusions {
			if exclusion.Reason != "declared_maturity" {
				t.Fatalf("unexpected absence reason: %#v", exclusion)
			}
		}
		snapshot, err := NewDocumentSnapshot(context.Background(), src)
		if err != nil {
			t.Fatalf("NewDocumentSnapshot: %v", err)
		}
		receipt := snapshot.Receipt()
		if receipt.ExcludedSourceCount != 4 || receipt.ExclusionDigest == "" || len(receipt.Exclusions) != 4 {
			t.Fatalf("snapshot exclusion receipt = %#v, want four exclusions and a digest", receipt)
		}
	})

	t.Run("template generated design contract is an explicit exclusion", func(t *testing.T) {
		repo := t.TempDir()
		scenariosRoot := filepath.Join(repo, "scenarios")
		templateRoot := filepath.Join(repo, "templates", "scenarios", "sample")
		if err := os.MkdirAll(scenariosRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(templateRoot, "template.json"), `{"docs":{"generatedDesignContract":"DESIGN.md"}}`)
		writeFile(t, filepath.Join(templateRoot, "docs", "manifest.json"), `{"sections":[{"documents":[{"path":"../DESIGN.md","docType":"design","title":"Design Contract","maturity":"active"}]}]}`)
		src, err := NewDocSource(scenariosRoot)
		if err != nil {
			t.Fatal(err)
		}
		docs, exclusions, err := src.LoadSnapshot(context.Background())
		if err != nil {
			t.Fatalf("LoadSnapshot: %v", err)
		}
		if len(docs) != 0 || len(exclusions) != 1 {
			t.Fatalf("snapshot docs/exclusions = %d/%#v, want 0/one", len(docs), exclusions)
		}
		if exclusions[0].Path != "templates/scenarios/sample/DESIGN.md" || exclusions[0].Reason != "template_generated_output" {
			t.Fatalf("template output exclusion = %#v", exclusions[0])
		}
	})

	t.Run("manifest document is not a regular file", func(t *testing.T) {
		repo := t.TempDir()
		scenariosRoot := filepath.Join(repo, "scenarios")
		if err := os.MkdirAll(scenariosRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(repo, "docs", "manifest.json"), `{"sections":[{"documents":[{"path":"folder.md"}]}]}`)
		if err := os.MkdirAll(filepath.Join(repo, "docs", "folder.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		src, _ := NewDocSource(scenariosRoot)
		if docs, err := src.LoadAll(context.Background()); err == nil || docs != nil {
			t.Fatalf("LoadAll returned partial corpus for unreadable source: docs=%d err=%v", len(docs), err)
		}
	})

	t.Run("unexpected walk failure", func(t *testing.T) {
		_, scenariosRoot := buildFixtureRepo(t)
		src, _ := NewDocSource(scenariosRoot)
		walkErr := errors.New("injected walk failure")
		src.walkDir = func(root string, fn fs.WalkDirFunc) error {
			if root == src.repoRoot {
				return filepath.WalkDir(root, fn)
			}
			return walkErr
		}
		if docs, err := src.LoadAll(context.Background()); !errors.Is(err, walkErr) || docs != nil {
			t.Fatalf("LoadAll returned partial corpus after walk error: docs=%d err=%v", len(docs), err)
		}
	})

	t.Run("manifest discovery walk failure", func(t *testing.T) {
		_, scenariosRoot := buildFixtureRepo(t)
		src, _ := NewDocSource(scenariosRoot)
		walkErr := errors.New("injected manifest discovery failure")
		src.walkDir = func(string, fs.WalkDirFunc) error { return walkErr }
		if docs, err := src.LoadAll(context.Background()); !errors.Is(err, walkErr) || docs != nil {
			t.Fatalf("LoadAll returned partial corpus after manifest walk error: docs=%d err=%v", len(docs), err)
		}
	})
}

func TestDocSourceKeepsExplicitExclusions(t *testing.T) {
	_, scenariosRoot := buildFixtureRepo(t)
	large := filepath.Join(scenariosRoot, "foo", "docs", "large.md")
	writeFile(t, large, strings.Repeat("x", maxDocBytes+1))
	src, _ := NewDocSource(scenariosRoot)
	docs, err := src.LoadAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byID := loadByID(docs)
	for _, id := range []string{
		"scenarios/foo/docs/internal/PROGRESS.md", // tracker file
		"scenarios/foo/docs/schema.json",          // excluded extension
		"scenarios/foo/docs/large.md",             // size limit
	} {
		if _, ok := byID[id]; ok {
			t.Errorf("intentionally excluded source was indexed: %s", id)
		}
	}
	if _, ok := byID["scenarios/foo/node_modules/pkg/docs/manifest.json"]; ok {
		t.Fatal("manifest under pruned node_modules was discovered")
	}
}

func TestDocSourceSweepsUnmanifestedDocs(t *testing.T) {
	_, scenariosRoot := buildFixtureRepo(t)
	src, _ := NewDocSource(scenariosRoot)
	docs, _ := src.LoadAll(context.Background())
	byID := loadByID(docs)

	// The un-manifested doc under foo/docs is indexed by the sweep, with
	// inferred metadata and the sweep origin.
	runbook, ok := byID["scenarios/foo/docs/operations/RUNBOOK.md"]
	if !ok {
		t.Fatal("filesystem sweep missed un-manifested doc scenarios/foo/docs/operations/RUNBOOK.md")
	}
	if runbook.Meta[MetaSource] != SourceSweep {
		t.Errorf("swept doc source = %v, want %q", runbook.Meta[MetaSource], SourceSweep)
	}
	if runbook.Meta[MetaScope] != ScopeScenario || runbook.Meta[MetaScenario] != "foo" {
		t.Errorf("swept doc scope/scenario = %v/%v", runbook.Meta[MetaScope], runbook.Meta[MetaScenario])
	}
	if runbook.Meta[MetaTitle] != "Runbook" {
		t.Errorf("swept doc title = %v, want inferred first heading", runbook.Meta[MetaTitle])
	}
	// Ancestor path prefixes are stored for server-side path scope.
	prefixes, _ := runbook.Meta[MetaPathPrefixes].([]string)
	if !containsStr(prefixes, "scenarios/foo/docs/operations") || !containsStr(prefixes, "scenarios/foo") {
		t.Errorf("swept doc path_prefixes = %v, want ancestor dirs", prefixes)
	}

	// Status-tracker files are excluded from the sweep.
	if _, ok := byID["scenarios/foo/docs/internal/PROGRESS.md"]; ok {
		t.Error("sweep indexed a PROGRESS.md status tracker; it should be excluded")
	}

	// A manifest-listed doc still wins its richer origin (dedup favors manifest).
	if setup := byID["scenarios/foo/docs/guides/SETUP.md"]; setup.Meta[MetaSource] != SourceManifest {
		t.Errorf("manifest doc source = %v, want manifest (sweep must not override)", setup.Meta[MetaSource])
	}
}

func TestDocSourceMetadataAndScope(t *testing.T) {
	_, scenariosRoot := buildFixtureRepo(t)
	src, _ := NewDocSource(scenariosRoot)
	docs, _ := src.LoadAll(context.Background())
	byID := loadByID(docs)

	// Project doc: scope=project, no scenario.
	qs := byID["docs/QUICKSTART.md"]
	if qs.Meta[MetaScope] != ScopeProject || qs.Meta[MetaScenario] != "" {
		t.Errorf("QUICKSTART scope/scenario = %v/%v", qs.Meta[MetaScope], qs.Meta[MetaScenario])
	}
	if qs.Meta[MetaTitle] != "Quick Start" {
		t.Errorf("QUICKSTART title = %v", qs.Meta[MetaTitle])
	}

	// Manifest-listed README carries v2 metadata and is sourced from the manifest
	// (not the supplement), with scope=scenario/scenario=foo.
	readme := byID["scenarios/foo/README.md"]
	if readme.Meta[MetaScope] != ScopeScenario || readme.Meta[MetaScenario] != "foo" {
		t.Errorf("foo README scope/scenario = %v/%v", readme.Meta[MetaScope], readme.Meta[MetaScenario])
	}
	if readme.Meta[MetaSource] != SourceManifest {
		t.Errorf("foo README source = %v, want manifest (dedup favors manifest)", readme.Meta[MetaSource])
	}
	if readme.Meta[MetaDocType] != "readme" || readme.Meta[MetaMaturity] != "active" {
		t.Errorf("foo README docType/maturity = %v/%v", readme.Meta[MetaDocType], readme.Meta[MetaMaturity])
	}
	if aud, _ := readme.Meta[MetaAudience].([]string); len(aud) != 2 {
		t.Errorf("foo README audience = %v", readme.Meta[MetaAudience])
	}

	// Un-manifested scenario README comes from the supplement.
	bar := byID["scenarios/bar/README.md"]
	if bar.Meta[MetaSource] != SourceReadme || bar.Meta[MetaScenario] != "bar" {
		t.Errorf("bar README source/scenario = %v/%v", bar.Meta[MetaSource], bar.Meta[MetaScenario])
	}

	// Federation contract fields present and repo-relative.
	if readme.Meta[MetaRelativePath] != "scenarios/foo/README.md" {
		t.Errorf("relative_path = %v", readme.Meta[MetaRelativePath])
	}
	if readme.Meta[MetaPath] != "scenarios/foo/README.md" {
		t.Errorf("path = %v", readme.Meta[MetaPath])
	}
}

func TestDocSourceContentHashStableAndSensitive(t *testing.T) {
	_, scenariosRoot := buildFixtureRepo(t)
	src, _ := NewDocSource(scenariosRoot)

	first, _ := src.LoadAll(context.Background())
	h1 := loadByID(first)["docs/QUICKSTART.md"].ContentHash
	if h1 == "" {
		t.Fatal("content hash empty")
	}

	// Re-load without changes: hash stable.
	second, _ := src.LoadAll(context.Background())
	if h2 := loadByID(second)["docs/QUICKSTART.md"].ContentHash; h2 != h1 {
		t.Fatalf("content hash unstable: %q != %q", h2, h1)
	}

	// Change the body: hash must change.
	writeFile(t, filepath.Join(scenariosRoot, "..", "docs", "QUICKSTART.md"), "# Quick Start\n\nNow with more words.")
	third, _ := src.LoadAll(context.Background())
	if h3 := loadByID(third)["docs/QUICKSTART.md"].ContentHash; h3 == h1 {
		t.Fatal("content hash did not change after body edit")
	}
}

func TestNewDocSourceRejectsEmptyRoot(t *testing.T) {
	if _, err := NewDocSource(""); err == nil {
		t.Fatal("expected error for empty scenarios root")
	}
	if _, err := NewDocSource(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
		t.Fatal("expected error for missing scenarios root")
	}
}

func TestInferHelpers(t *testing.T) {
	if got := titleFromPath("scenarios/foo/docs/internal/ERROR-HANDLING.md"); got != "Error Handling" {
		t.Errorf("titleFromPath = %q", got)
	}
	if got := inferDocType("a/README.md"); got != "readme" {
		t.Errorf("inferDocType README = %q", got)
	}
	if got := inferDocType("a/PRD.md"); got != "prd" {
		t.Errorf("inferDocType PRD = %q", got)
	}
	if got := inferDocType("a/guides/x.md"); got != "doc" {
		t.Errorf("inferDocType other = %q", got)
	}
	if got := firstHeading("\n\nsome text\n# Later\n"); got != "" {
		t.Errorf("firstHeading should ignore headings after prose start? got %q", got)
	}
}

// [REQ:KO-KB-003]
func TestKnowledgeMetadataChangesInvalidateSourceAndSurviveChunks(t *testing.T) {
	root := t.TempDir()
	scenarios := filepath.Join(root, "scenarios")
	if err := os.MkdirAll(scenarios, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "docs", "rule.md"), "# Rule\nHistorical observation only.")
	manifest := filepath.Join(root, "docs", "manifest.json")
	writeFile(t, manifest, `{"sections":[{"documents":[{"path":"rule.md","knowledgeStatus":"historical","operatingSystems":["linux","windows"],"verifiedOperatingSystems":["linux"],"supersededBy":["docs/current.md"]}]}]}`)
	source, err := NewDocSource(scenarios)
	if err != nil {
		t.Fatal(err)
	}
	docs, err := source.LoadAll(context.Background())
	if err != nil || len(docs) != 1 {
		t.Fatalf("%v %+v", err, docs)
	}
	if docs[0].Meta["knowledge_status"] != "historical" {
		t.Fatal("lost status")
	}
	chunks, err := pkg.NewMarkdownChunker().Chunk(docs[0])
	if err != nil || len(chunks) == 0 {
		t.Fatalf("chunking: %v", err)
	}
	for _, chunk := range chunks {
		if chunk.Meta["knowledge_status"] != "historical" {
			t.Fatal("chunk lost authority")
		}
		if len(chunk.Meta["verified_operating_systems"].([]string)) != 1 {
			t.Fatal("chunk lost applicability")
		}
	}
	oldHash := docs[0].ContentHash
	writeFile(t, manifest, `{"sections":[{"documents":[{"path":"rule.md","knowledgeStatus":"superseded","operatingSystems":["linux","windows"],"verifiedOperatingSystems":["linux"],"supersededBy":["docs/current.md"]}]}]}`)
	docs, err = source.LoadAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if docs[0].ContentHash == oldHash {
		t.Fatal("metadata edit did not invalidate indexing")
	}
	if docs[0].Meta["knowledge_status"] != "superseded" {
		t.Fatal("supersession lost")
	}
}
