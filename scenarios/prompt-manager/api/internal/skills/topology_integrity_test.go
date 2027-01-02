package skills

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"prompt-manager/internal/store"
)

func TestPinnedReadUsesScenarioSkillFrontmatterRevision(t *testing.T) {
	config := t.TempDir()
	scenarios := t.TempDir()
	for _, fixture := range []struct {
		id       string
		metadata string
	}{
		{"scenario-revised", "metadata:\n  revision: 3 # source revision\n"},
		{"scenario-inline", "metadata: {revision: 4}\n"},
		{"scenario-unversioned", ""},
		{"scenario-bad-revision", "metadata: {revision: invalid}\n"},
	} {
		dir := filepath.Join(scenarios, "example", "skills", fixture.id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		source := "---\nname: " + fixture.id + "\ndescription: Example skill\n" + fixture.metadata + "---\nSame instruction body.\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(config, "skills", "packs", "core", "pack-versioned")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: pack-versioned\ndescription: Example skill\nmetadata: {revision: 3}\n---\nSame instruction body.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveJSON(filepath.Join(dir, "skill.json"), &store.Skill{
		ID: "pack-versioned", Name: "pack-versioned", Description: "Example skill",
		Entry: "SKILL.md", Timestamps: store.Timestamps{Revision: 9},
	}); err != nil {
		t.Fatal(err)
	}

	registry := store.NewFileSkillStoreWithScenarioRoots(config, scenarios)
	handler := NewHandlers(NewStoreAdapter(registry, store.NewFileContentIO()), &MockMetricsService{}, config)
	req := httptest.NewRequest(http.MethodPost, "/skills/read", strings.NewReader(`{
		"identifiers": ["scenario-revised", "scenario-inline", "scenario-unversioned", "scenario-bad-revision", "pack-versioned"],
		"output": "both",
		"variantPolicy": "pinned"
	}`))
	rec := httptest.NewRecorder()
	handler.Read(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("read status = %d, body = %s", rec.Code, rec.Body)
	}
	var result ReadResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	want := []int{3, 4, 1, 1, 9}
	if len(result.Skills) != len(want) {
		t.Fatalf("read returned %d skills, want %d", len(result.Skills), len(want))
	}
	for i, skill := range result.Skills {
		if skill.Revision != want[i] {
			t.Errorf("%s revision = %d, want %d", skill.ID, skill.Revision, want[i])
		}
		if skill.Content != "Same instruction body.\n" {
			t.Errorf("%s content = %q", skill.ID, skill.Content)
		}
	}
}

func TestScenarioPackSkillsResolveThroughReadIndex(t *testing.T) {
	if !slices.Contains(Folders, "scenario") {
		t.Fatal(`Folders must include "scenario" so scenario-owned skills are readable`)
	}
	if slices.Contains(WritableFolders, "scenario") {
		t.Fatal(`WritableFolders must not include "scenario"`)
	}

	repoRoot := findRepoRoot(t)
	scenarioRoot := filepath.Join(repoRoot, "scenarios")
	configRoot := t.TempDir()
	fileStore := store.NewFileSkillStoreWithScenarioRoots(configRoot, scenarioRoot)
	indexed, err := loadIndexedSkills(NewStoreAdapter(fileStore, store.NewFileContentIO()))
	if err != nil {
		t.Fatalf("load scenario skill index: %v", err)
	}

	want := 0
	entries, err := os.ReadDir(scenarioRoot)
	if err != nil {
		t.Fatalf("read scenarios: %v", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(scenarioRoot, entry.Name(), "skills", "*", "SKILL.md"))
		want += len(matches)
	}
	if want == 0 {
		t.Fatal("expected scenario-owned skills in the repository")
	}

	seen := 0
	for _, skill := range indexed {
		if skill.folder != "scenario" {
			continue
		}
		seen++
		if matches := resolveIdentifier(skill.meta.ID, "id", indexed); len(matches) != 1 {
			t.Fatalf("scenario skill %q resolves to %d entries, want exactly 1", skill.meta.ID, len(matches))
		}
	}
	if seen != want {
		t.Fatalf("scenario skill index contains %d skills, found %d scenario SKILL.md files", seen, want)
	}
}

func TestSkillIDHasOneAuthoritativeSource(t *testing.T) {
	repoRoot := findRepoRoot(t)
	patterns := []string{
		filepath.Join(repoRoot, "scenarios", "*", "skills", "*", "SKILL.md"),
		filepath.Join(repoRoot, "scenarios", "prompt-manager", "store", "skills", "packs", "*", "*", "SKILL.md"),
	}
	sources := make(map[string]string)
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatalf("glob skill sources: %v", err)
		}
		for _, match := range matches {
			if strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(match)))), ".") {
				continue // hidden scenario worktrees are not canonical skill owners
			}
			id := filepath.Base(filepath.Dir(match))
			if previous, exists := sources[id]; exists {
				t.Fatalf("skill %q has duplicate authoritative sources: %s and %s", id, previous, match)
			}
			sources[id] = match
		}
	}
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find repository root")
		}
		dir = parent
	}
}

func TestThirdPartyVendorSkillsResolveThroughReadIndexButStayReadOnly(t *testing.T) {
	if !slices.Contains(Folders, "vendor") {
		t.Fatal(`Folders must include "vendor" so reviewed third-party skills are readable`)
	}
	if slices.Contains(WritableFolders, "vendor") {
		t.Fatal(`WritableFolders must not include "vendor"`)
	}
	configRoot := t.TempDir()
	skillDir := filepath.Join(configRoot, "skills", "packs", "vendor", "brag")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: brag\ndescription: third-party\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skill := &store.Skill{BaseEntity: store.BaseEntity{Kind: store.KindSkill, SchemaVersion: store.CurrentSchemaVersion}, ID: "brag", Name: "brag", Status: store.StatusActive, Entry: "SKILL.md", Origin: &store.SkillOrigin{Kind: store.OriginImported, SourceURL: "https://github.com/latent-spaces/brag", Commit: "1f8d9ade", License: "MIT", Review: store.SkillReview{Verdict: store.ReviewVerdictPassed, Reviewer: "operator"}}}
	if err := store.SaveJSON(filepath.Join(skillDir, "skill.json"), skill); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveJSON(filepath.Join(configRoot, "skills", "_pack-order.json"), &store.PackOrder{ActivePacks: []string{"local", "core", "vendor"}}); err != nil {
		t.Fatal(err)
	}
	indexed, err := loadIndexedSkills(NewStoreAdapter(store.NewFileSkillStore(configRoot), store.NewFileContentIO()))
	if err != nil {
		t.Fatalf("load vendor skill index: %v", err)
	}
	for _, entry := range indexed {
		if entry.meta.ID == "brag" {
			if entry.folder != "vendor" || entry.meta.Origin == nil || entry.meta.Origin.SourceURL != "https://github.com/latent-spaces/brag" {
				t.Fatalf("vendor skill indexed without its origin: %#v", entry)
			}
			return
		}
	}
	t.Fatal("reviewed vendor skill missing from read index")
}
