package projection

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBasePackProjectsTaskTimeProgramDiscoverySkill(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	packPath := filepath.Join(repoRoot, "scenarios", "prompt-manager", "store", "skills", "_base-pack.json")
	pack, err := LoadBasePack(packPath)
	if err != nil {
		t.Fatal(err)
	}
	selected := false
	for _, id := range pack.Skills {
		selected = selected || id == "program-discovery"
	}
	if !selected {
		t.Fatal("program-discovery is not in the governed native startup pack")
	}
	sourceRoot := filepath.Join(repoRoot, "scenarios", "prompt-manager", "store", "skills", "packs")
	target := t.TempDir()
	result, err := Project(sourceRoot, target, pack, func(id string) (string, error) {
		if id == "implementation-plan-execution" {
			return filepath.Join(repoRoot, "scenarios", "plan-manager", "skills", id), nil
		}
		return filepath.Join(sourceRoot, "core", id), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Skills) != len(pack.Skills) || result.ResidentTokens == 0 || result.ResidentTokens > pack.MaxTokens {
		t.Fatalf("unexpected projected result: %+v", result)
	}
	projected, err := os.ReadFile(filepath.Join(target, "program-discovery", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"neutral words", "Search by task family", "Tests and evidence:", "Scenario operations:", "Plans:", "Cross-owner work:", "Research and media:", "image-processing jobs", "prompt-manager skill read <id>", "test-genie.run-evidence", "program-runtime.supervision-sweep", "program-runtime.scenario-triage", "program-runtime.scenario-wait", "program-runtime.prepare-operation", "plan-manager.plan-inventory", "plan-manager.plan-read", "research-desk.operator-overview", "launch-video", "include_discover=true", "partial/degraded rank", "unrelated top result", "Leave caller and provenance unset"} {
		if !strings.Contains(string(projected), want) {
			t.Fatalf("native projection lacks %q", want)
		}
	}
}

func TestProjectRejectsQuarantinedImportedSkill(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	dir := filepath.Join(source, "vendor-skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: vendor-skill\ndescription: pending\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	metadata := map[string]any{"origin": map[string]any{"kind": "imported", "review": map[string]string{"verdict": "pending"}}}
	encoded, _ := json.Marshal(metadata)
	if err := os.WriteFile(filepath.Join(dir, "skill.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Project(source, target, BasePack{Skills: []string{"vendor-skill"}, MaxSkills: 1, MaxTokens: 100}); err == nil {
		t.Fatal("expected quarantined skill rejection")
	}
}

func TestProjectIsScopedIdempotentAndPreservesUnselectedSkills(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	for _, id := range []string{"alpha", "beta"} {
		dir := filepath.Join(source, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := "---\nname: \"" + id + "\"\ndescription: \"A skill\"\n---\nbody\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pack := BasePack{Skills: []string{"alpha", "beta"}, MaxSkills: 8, MaxTokens: 1000}
	first, err := Project(source, target, pack)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Skills) != 2 || first.ResidentTokens == 0 {
		t.Fatalf("unexpected first result: %#v", first)
	}
	before, err := os.ReadFile(filepath.Join(target, "alpha", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Project(source, target, BasePack{Skills: []string{"alpha"}, MaxSkills: 8, MaxTokens: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "beta", "SKILL.md")); err != nil {
		t.Fatalf("unselected skill must survive: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(target, "alpha", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("projection was not idempotent")
	}
}

func TestProjectUsesRegistrySourceAfterSkillMoves(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	dir := filepath.Join(source, "scenario", "skills", "execution")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: execution\ndescription: Current shared-worktree policy\n---\nBroad validation is advisory.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	resolve := func(id string) (string, error) { return dir, nil }
	if _, err := Project(filepath.Join(source, "retired-packs"), target, BasePack{Skills: []string{"execution"}}, resolve); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "execution", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "Broad validation is advisory.") {
		t.Fatalf("stale projection: %s", got)
	}
}

func TestProjectRejectsResidentOverageBeforeWriting(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	dir := filepath.Join(source, "large")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: large\ndescription: this description is deliberately over the ceiling\n---\nbody\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Project(source, target, BasePack{Skills: []string{"large"}, MaxSkills: 1, MaxTokens: 1}); err == nil {
		t.Fatal("expected resident-token ceiling refusal")
	}
	if _, err := os.Stat(filepath.Join(target, "large", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("over-budget projection wrote content: %v", err)
	}
}
