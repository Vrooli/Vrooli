package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func writeCleanSourceFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func cleanSourceFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeCleanSourceFile(t, root, "go.mod", "module github.com/vrooli/vrooli\n\ngo 1.26.0\n")
	writeCleanSourceFile(t, root, "shared/shared.go", "package shared\n")
	writeCleanSourceFile(t, root, "other/other.go", "package other\n")
	writeCleanSourceFile(t, root, "scenarios/scenario-to-desktop/runtime/go.mod", "module github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime\n\ngo 1.26.0\n")
	writeCleanSourceFile(t, root, "scenarios/scenario-to-desktop/runtime/main.go", "package main\nfunc main() {}\n")
	writeCleanSourceFile(t, root, "scenarios/demo/.vrooli/service.json", `{
  "components": {
    "api": {"build": {"kind": "go_module", "dir": "api"}},
    "ui": {"build": {"kind": "pnpm_vite", "dir": "ui"}}
  },
  "cli": {"enabled": true, "adapter": {"kind": "go_module", "module_dir": "cli"}}
}`)
	writeCleanSourceFile(t, root, "scenarios/demo/api/go.mod", "module fixture/demo/api\n\ngo 1.26.0\n\nrequire github.com/vrooli/vrooli v0.0.0\n\nreplace github.com/vrooli/vrooli => ../../../\n")
	writeCleanSourceFile(t, root, "scenarios/demo/api/main.go", "package main\nimport _ \"github.com/vrooli/vrooli/shared\"\nfunc main() {}\n")
	writeCleanSourceFile(t, root, "scenarios/demo/cli/go.mod", "module fixture/demo/cli\n\ngo 1.26.0\n")
	writeCleanSourceFile(t, root, "scenarios/demo/cli/main.go", "package main\nfunc main() {}\n")
	writeCleanSourceFile(t, root, "scenarios/demo/ui/package.json", "{}\n")
	writeCleanSourceFile(t, root, "scenarios/demo/ui/pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
	return root
}

func TestCandidateCheckAcceptsCompletePinnedSource(t *testing.T) {
	root := cleanSourceFixture(t)
	p := CandidateProject{RepoRoot: root}
	if err := p.Check(t.Context(), root, "demo", "linux-amd64"); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(t.Context(), "relative", "demo", "linux-amd64"); err == nil {
		t.Fatal("accepted an unpinned source directory")
	}
	if err := p.Check(t.Context(), root, "demo", "unknown"); err == nil {
		t.Fatal("accepted an unknown platform")
	}
}

func TestCandidateCheckRefusesIncompletePinnedSource(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, root string)
		want   string
	}{
		{
			name: "missing Go import",
			mutate: func(t *testing.T, root string) {
				writeCleanSourceFile(t, root, "scenarios/demo/api/main.go", "package main\nimport _ \"fixture/demo/api/missing\"\nfunc main() {}\n")
			},
			want: "missing",
		},
		{
			name: "missing shared package",
			mutate: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "shared/shared.go")); err != nil {
					t.Fatal(err)
				}
			},
			want: "shared",
		},
		{
			name: "missing embedded peer",
			mutate: func(t *testing.T, root string) {
				writeCleanSourceFile(t, root, "scenarios/demo/.vrooli/service.json", `{
  "components": {"api": {"build": {"kind": "go_module", "dir": "api"}}},
  "dependencies": {"scenarios": {"peer": {"bundle_policy": "embed"}}}
}`)
			},
			want: `scenario "peer"`,
		},
		{
			name: "missing pnpm lock",
			mutate: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "scenarios/demo/ui/pnpm-lock.yaml")); err != nil {
					t.Fatal(err)
				}
			},
			want: "pnpm-lock.yaml",
		},
		{
			name: "missing runtime-home apps entry",
			mutate: func(t *testing.T, root string) {
				path := filepath.Join(root, ".vrooli", "repo-contract.json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]any
				if err := json.Unmarshal(data, &doc); err != nil {
					t.Fatal(err)
				}
				runtimeHome, ok := doc["runtime_home"].(map[string]any)
				if !ok {
					t.Fatal("fixture contract has no runtime_home")
				}
				entries, ok := runtimeHome["entries"].(map[string]any)
				if !ok {
					t.Fatal("fixture contract has no runtime_home.entries")
				}
				delete(entries, "apps")
				updated, err := json.MarshalIndent(doc, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(updated, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
			},
			want: `"apps"`,
		},
		{
			name: "module drift",
			mutate: func(t *testing.T, root string) {
				writeCleanSourceFile(t, root, "scenarios/demo/api/go.mod", "module fixture/demo/api\n\ngo 1.26.0\n\nrequire (\n\texample.com/drift v1.0.0\n\tgithub.com/vrooli/vrooli v0.0.0\n)\n\nreplace github.com/vrooli/vrooli => ../../../\n")
				writeCleanSourceFile(t, root, "scenarios/demo/api/main.go", "package main\nimport _ \"example.com/drift\"\nfunc main() {}\n")
			},
			want: "drift",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := cleanSourceFixture(t)
			tc.mutate(t, root)
			err := CandidateProject{RepoRoot: root}.Check(t.Context(), root, "demo", "linux-amd64")
			if err == nil || !strings.Contains(err.Error(), "incomplete pinned source") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Check = %v, want incomplete source containing %q", err, tc.want)
			}
		})
	}
}
