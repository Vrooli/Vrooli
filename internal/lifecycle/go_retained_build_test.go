package lifecycle

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestRetainableGoComponentsCarryRuntimeHomeWithSourceIdentity(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	path := filepath.Join(root, "scenarios", "desktop")
	if err := os.MkdirAll(filepath.Join(path, ".vrooli"), 0700); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{Path: path, Slug: "desktop"}
	component := lifecycleFixtureManifest("desktop").Components["api"]
	target := componentBuildTarget{Entry: ".", Output: "api/desktop"}
	build := func() goBuildInvocation {
		t.Helper()
		invocation, err := componentGoBuildInvocation(root, item, component, target, target.Output, nil)
		if err != nil {
			t.Fatal(err)
		}
		return invocation
	}
	if args := build().BuildArgv; slices.Contains(args, "-ldflags") {
		t.Fatalf("ordinary component acquired release metadata: %v", args)
	}
	declaration := filepath.Join(path, ".vrooli", "runtime-release.json")
	if err := os.WriteFile(declaration, []byte(`{"version":1,"state_contract":"test-v1","paths":["api/desktop"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	home, err := repocontract.RuntimeHomeBuildFlag(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range []string{"", "main.SourceIdentity"} {
		component.Build.SourceIdentitySymbol = symbol
		invocation := build()
		flags := invocation.BuildArgv
		i := slices.Index(flags, "-ldflags")
		if i < 0 || i+1 >= len(flags) || slices.Contains(flags[i+1:], "-ldflags") {
			t.Fatalf("expected one linker argument for %q", symbol)
		}
		expected := home
		if symbol != "" {
			if !strings.HasPrefix(invocation.SourceIdentity, "sha256:") {
				t.Fatal("source identity missing")
			}
			expected = "-X " + symbol + "=" + invocation.SourceIdentity + " " + home
		}
		if flags[i+1] != expected {
			t.Fatalf("linker did not bind the complete release metadata for %q", symbol)
		}
	}
}
