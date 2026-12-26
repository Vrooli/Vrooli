package lifecycle

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/scenario"
)

// freshnessTestScene builds a repo with one scenario whose api/ module has a
// repo-root replace and a binary that is newer than its sources. Returns the
// repo root, the scenario path, the binary path, and the main.go path.
func freshnessTestScene(t *testing.T) (repoRoot, appPath, binPath, srcPath string) {
	t.Helper()
	repoRoot = t.TempDir()
	appPath = filepath.Join(repoRoot, "scenarios", "alpha")
	apiDir := filepath.Join(appPath, "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatalf("mkdir api: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	srcPath = filepath.Join(apiDir, "main.go")
	if err := os.WriteFile(srcPath, []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(apiDir, "go.mod"), []byte("module alpha\n\nreplace github.com/vrooli/vrooli => ../../..\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.Chtimes(srcPath, old, old); err != nil {
		t.Fatalf("chtimes src: %v", err)
	}
	binPath = filepath.Join(apiDir, "alpha-api")
	if err := os.WriteFile(binPath, []byte("\x7fELFbinary"), 0o755); err != nil {
		t.Fatalf("write bin: %v", err)
	}
	newer := time.Now()
	if err := os.Chtimes(binPath, newer, newer); err != nil {
		t.Fatalf("chtimes bin: %v", err)
	}
	return repoRoot, appPath, binPath, srcPath
}

func freshnessTestItem(appPath string) scenario.Scenario {
	return scenario.Scenario{
		Slug: "alpha",
		Path: appPath,
		Manifest: scenario.ServiceManifest{
			Components: map[string]scenario.Component{
				"api": {
					Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/alpha-api"},
					Run:   scenario.ComponentRun{Argv: []string{"{{bin.api}}"}},
				},
			},
		},
	}
}

func freshnessBinaryCheck() scenario.ConditionCheck {
	return scenario.ConditionCheck{Type: "binaries", Targets: []string{"api/alpha-api"}}
}

func TestEmbeddedSourceIdentityChangeMakesComponentArtifactStale(t *testing.T) {
	repoRoot, appPath, _, _ := freshnessTestScene(t)
	item := freshnessTestItem(appPath)
	component := item.Manifest.Components["api"]
	component.Build.SourceIdentitySymbol = "alpha/buildidentity.SourceIdentity"
	item.Manifest.Components["api"] = component
	readme := filepath.Join(appPath, "README.md")
	if err := os.WriteFile(readme, []byte("first identity input"), 0o644); err != nil {
		t.Fatal(err)
	}

	deps := defaultHostProbeDeps()
	before, err := componentFreshnessArtifactsForItem(context.Background(), repoRoot, item, "api", component, deps)
	if err != nil || len(before) != 1 {
		t.Fatalf("before identity artifacts: %v, %v", before, err)
	}
	if err := (&Runner{Root: repoRoot}).stampArtifactFreshness(before[0]); err != nil {
		t.Fatalf("stamp old identity: %v", err)
	}
	if err := os.WriteFile(readme, []byte("changed identity input"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := componentFreshnessArtifactsForItem(context.Background(), repoRoot, item, "api", component, deps)
	if err != nil || len(after) != 1 {
		t.Fatalf("after identity artifacts: %v, %v", after, err)
	}
	// README.md is authored scenario input but not part of the Go package's
	// compile input set, so only the embedded identity key should go stale.
	if !reflect.DeepEqual(before[0].Spec.Inputs, after[0].Spec.Inputs) {
		t.Fatalf("Go compile inputs changed unexpectedly: before=%v after=%v", before[0].Spec.Inputs, after[0].Spec.Inputs)
	}
	if before[0].KeyInputs["embedded_source_identity"] == after[0].KeyInputs["embedded_source_identity"] {
		t.Fatal("scenario source identity did not change after authored documentation changed")
	}
	verdict, err := (&Runner{Root: repoRoot}).evaluateArtifactFreshnessContext(context.Background(), after[0], deps)
	if err != nil {
		t.Fatalf("evaluate changed source identity: %v", err)
	}
	if !verdict.Stale {
		t.Fatal("artifact with stale embedded source identity was considered fresh")
	}
}

func TestBinariesFreshnessBootstrapStampsManifest(t *testing.T) {
	repoRoot, appPath, binPath, _ := freshnessTestScene(t)
	r := &Runner{Root: repoRoot}
	item := freshnessTestItem(appPath)

	stale, _, err := r.binariesFreshness(item, freshnessBinaryCheck())
	if err != nil {
		t.Fatalf("binariesFreshness: %v", err)
	}
	if !stale {
		t.Fatal("a runnable artifact without a manifest must be stale")
	}
	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, item.Manifest.Components["api"], defaultHostProbeDeps())
	if err != nil || len(artifacts) != 1 {
		t.Fatalf("freshness artifacts: %v", err)
	}
	if err := r.stampArtifactFreshness(artifacts[0]); err != nil {
		t.Fatalf("stamp manifest: %v", err)
	}
	// The explicit build stamp should make the next check manifest-authoritative.
	manifestPath := cliutil.FreshnessManifestPath(binPath)
	if _, err := os.Stat(manifestPath); err != nil {
		t.Fatalf("expected manifest stamped at %s: %v", manifestPath, err)
	}
}

func TestBinariesFreshnessManifestAuthoritative(t *testing.T) {
	repoRoot, appPath, _, srcPath := freshnessTestScene(t)
	r := &Runner{Root: repoRoot}
	item := freshnessTestItem(appPath)
	check := freshnessBinaryCheck()

	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, item.Manifest.Components["api"], defaultHostProbeDeps())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.stampArtifactFreshness(artifacts[0]); err != nil {
		t.Fatal(err)
	}

	// Editing the real input content must now read stale via the manifest.
	if err := os.WriteFile(srcPath, []byte("package main\nfunc main(){ _ = 1 }\n"), 0o644); err != nil {
		t.Fatalf("edit src: %v", err)
	}
	stale, reason, err := r.binariesFreshness(item, check)
	if err != nil {
		t.Fatalf("binariesFreshness: %v", err)
	}
	if !stale {
		t.Fatal("content edit to a real input must be stale")
	}
	if reason == "" {
		t.Fatal("stale reason should be populated")
	}
}

func TestBinariesFreshnessRejectsOtherCheckType(t *testing.T) {
	repoRoot, appPath, binPath, _ := freshnessTestScene(t)
	r := &Runner{Root: repoRoot}
	item := freshnessTestItem(appPath)
	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, item.Manifest.Components["api"], defaultHostProbeDeps())
	if err != nil || len(artifacts) != 1 {
		t.Fatalf("freshness artifacts: %v", err)
	}
	if err := r.stampArtifactFreshness(artifacts[0]); err != nil {
		t.Fatal(err)
	}
	path := cliutil.FreshnessManifestPath(binPath)
	manifest, ok, err := cliutil.ReadFreshnessManifest(path)
	if err != nil || !ok {
		t.Fatalf("read manifest: ok=%v err=%v", ok, err)
	}
	manifest.CheckType = "ui-bundle"
	if err := cliutil.WriteFreshnessManifest(path, manifest); err != nil {
		t.Fatal(err)
	}
	verdict, err := r.evaluateArtifactFreshness(artifacts[0], defaultHostProbeDeps())
	if err != nil || !verdict.Stale || verdict.Cause != "manifest check type mismatch" {
		t.Fatalf("wrong check type verdict = %+v, error = %v", verdict, err)
	}
}

func TestBinariesFreshnessUnrelatedScenarioEditStaysFresh(t *testing.T) {
	repoRoot, appPath, _, _ := freshnessTestScene(t)
	r := &Runner{Root: repoRoot}
	item := freshnessTestItem(appPath)
	check := freshnessBinaryCheck()

	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, item.Manifest.Components["api"], defaultHostProbeDeps())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.stampArtifactFreshness(artifacts[0]); err != nil {
		t.Fatal(err)
	}

	// Headline regression: editing an UNRELATED scenario anywhere under the
	// repo root (reachable only via the repo-root replace, which is excluded)
	// must NOT mark alpha stale.
	betaDir := filepath.Join(repoRoot, "scenarios", "beta", "api")
	if err := os.MkdirAll(betaDir, 0o755); err != nil {
		t.Fatalf("mkdir beta: %v", err)
	}
	if err := os.WriteFile(filepath.Join(betaDir, "main.go"), []byte("package main // beta edit"), 0o644); err != nil {
		t.Fatalf("write beta: %v", err)
	}
	stale, reason, err := r.binariesFreshness(item, check)
	if err != nil {
		t.Fatalf("binariesFreshness: %v", err)
	}
	if stale {
		t.Fatalf("unrelated scenario edit must not mark alpha stale, got reason %q", reason)
	}
}

func TestBinariesFreshnessToolchainChangeIsStale(t *testing.T) {
	repoRoot, appPath, binPath, _ := freshnessTestScene(t)
	r := &Runner{Root: repoRoot}
	item := freshnessTestItem(appPath)
	check := freshnessBinaryCheck()

	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, item.Manifest.Components["api"], defaultHostProbeDeps())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.stampArtifactFreshness(artifacts[0]); err != nil {
		t.Fatal(err)
	}

	// Simulate a toolchain upgrade by rewriting the recorded manifest's keyed
	// toolchain input. Identical source, different toolchain -> stale.
	manifestPath := cliutil.FreshnessManifestPath(binPath)
	m, ok, err := cliutil.ReadFreshnessManifest(manifestPath)
	if err != nil || !ok {
		t.Fatalf("read manifest: ok=%v err=%v", ok, err)
	}
	if m.KeyInputs == nil {
		m.KeyInputs = map[string]string{}
	}
	m.KeyInputs["toolchain"] = "go version go0.0.0 test/test"
	if err := cliutil.WriteFreshnessManifest(manifestPath, m); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	stale, reason, err := r.binariesFreshness(item, check)
	if err != nil {
		t.Fatalf("binariesFreshness: %v", err)
	}
	if !stale {
		t.Fatalf("toolchain change must mark stale, reason=%q", reason)
	}
}
