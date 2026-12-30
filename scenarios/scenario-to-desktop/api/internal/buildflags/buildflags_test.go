package buildflags

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func runtimeReleaseFixture(t *testing.T) (root, scenario string) {
	t.Helper()
	root = t.TempDir()
	working, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(working, "..", "..", "..", "..", ".."))
	contract, err := os.ReadFile(filepath.Join(repoRoot, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), contract, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/repo\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"templates", "scenarios", "resources", "packages", "cmd", "internal"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	scenario = filepath.Join(root, "scenarios", "demo")
	if err := os.MkdirAll(filepath.Join(scenario, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenario, ".vrooli", "runtime-release.json"), []byte(`{"version":1,"paths":["api"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, scenario
}

func TestRuntimeHomeFlagFollowsScenarioDeclaration(t *testing.T) {
	root, scenario := runtimeReleaseFixture(t)
	flag, err := RuntimeHomeFlag(scenario)
	if err != nil {
		t.Fatal(err)
	}
	want, err := repocontract.RuntimeHomeBuildFlag(root)
	if err != nil {
		t.Fatal(err)
	}
	if flag != want {
		t.Fatalf("RuntimeHomeFlag() = %q, want %q", flag, want)
	}

	plain := filepath.Join(root, "scenarios", "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if flag, err := RuntimeHomeFlag(plain); err != nil || flag != "" {
		t.Fatalf("RuntimeHomeFlag(plain) = %q, %v; want empty", flag, err)
	}
}

func TestRuntimeHomeCombinesExistingFlagsWithoutMutation(t *testing.T) {
	_, scenario := runtimeReleaseFixture(t)
	flag, err := RuntimeHomeFlag(scenario)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"separated", []string{"-mod=readonly", "-ldflags", "-s -w"}},
		{"inline", []string{"-mod=readonly", "-ldflags=-s -w"}},
		{"double dash", []string{"--ldflags=-s -w"}},
		{"missing", []string{"-mod=readonly"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.args = append(tc.args, ".")
			original := slices.Clone(tc.args)
			got, err := EnsureArgvRuntimeHome(scenario, tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(tc.args, original) {
				t.Fatal("EnsureArgvRuntimeHome mutated its input")
			}
			joined := strings.Join(got, " ")
			if strings.Count(joined, "-ldflags") != 1 || !strings.Contains(joined, flag) {
				t.Fatalf("wrong combined args: %q", joined)
			}
			if tc.name != "missing" && !strings.Contains(joined, "-s -w") {
				t.Fatalf("existing linker flags were dropped: %q", joined)
			}
			if again, err := EnsureArgvRuntimeHome(scenario, got); err != nil || !slices.Equal(got, again) {
				t.Fatalf("flag was duplicated: %q", again)
			}
		})
	}
}

func TestEnsureArgvRuntimeHomeInsertsBeforePackageOperand(t *testing.T) {
	_, scenario := runtimeReleaseFixture(t)
	argv := []string{"build", "-trimpath", "-buildvcs=false", "-o", "out", "."}
	got, err := EnsureArgvRuntimeHome(scenario, argv)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "-ldflags -X github.com/vrooli/vrooli/internal/buildinfo.RuntimeHomeSnapshotBase64=") || got[len(got)-1] != "." {
		t.Fatalf("unexpected argv: %q", joined)
	}
	again, err := EnsureArgvRuntimeHome(scenario, got)
	if err != nil || strings.Count(strings.Join(again, " "), "RuntimeHomeSnapshotBase64=") != 1 {
		t.Fatalf("duplicate or failed runtime home injection: %q, %v", strings.Join(again, " "), err)
	}
}

func TestRuntimeHomeRejectsCompetingLinkerFlags(t *testing.T) {
	_, scenario := runtimeReleaseFixture(t)
	for _, argv := range [][]string{
		{"build", "-ldflags", "-s", "-ldflags=-w", "."},
		{"build", "-ldflags", "-X github.com/vrooli/vrooli/internal/buildinfo.RuntimeHomeSnapshotBase64=elsewhere", "."},
		{"build", "-ldflags", "."},
	} {
		if _, err := EnsureArgvRuntimeHome(scenario, argv); err == nil {
			t.Errorf("accepted conflicting option %q", argv)
		}
	}
}
