package lifecycle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestScenarioBuildIdentityTracksAuthoredInputsAndIgnoresRuntimeOutputs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "PRD.md"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "bundle.js"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{
		Path: root,
		Slug: "alpha",
		Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
			"api": {
				Build: scenario.ComponentBuild{Kind: "go_module", Dir: ".", Output: "api/mock-api"},
			},
		}},
	}
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "api", "mock-api"), []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	first, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity() error = %v", err)
	}
	if first == "" {
		t.Fatal("scenarioBuildIdentity() returned empty identity")
	}
	runtimeReceipt := filepath.Join(root, ".vrooli", "runtime", "rehabilitation-evidence", "profile-receipt.json")
	if err := os.MkdirAll(filepath.Dir(runtimeReceipt), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtimeReceipt, []byte("generated owner receipt"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeReceiptIdentity, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity() after runtime receipt: %v", err)
	}
	if runtimeReceiptIdentity != first {
		t.Fatalf("ignored runtime receipt changed identity: first=%q afterReceipt=%q", first, runtimeReceiptIdentity)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "bundle.js"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity() after output change: %v", err)
	}
	if second != first {
		t.Fatalf("runtime output changed identity: first=%q second=%q", first, second)
	}
	if err := os.WriteFile(filepath.Join(root, "api", "mock-api"), []byte("new binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	third, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity() after component output change: %v", err)
	}
	if third != second {
		t.Fatalf("declared component output changed identity: first=%q third=%q", second, third)
	}
	if err := os.WriteFile(filepath.Join(root, "PRD.md"), []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}
	fourth, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity() after source change: %v", err)
	}
	if fourth == third {
		t.Fatal("authored source change did not change build identity")
	}
}

func TestScenarioBuildIdentityKeepsIgnoredCoverageSourceAndSkipsDeclaredCoverageOutputs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ignore := "coverage/\nui/coverage/\n!api/internal/coverage/\n!api/internal/coverage/**\n"
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(ignore), 0o644); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("api/internal/coverage/check.go", "package coverage\nconst Value = 1\n")
	write("coverage/index.html", "old report")
	write("ui/coverage/index.html", "old ui report")
	item := scenario.Scenario{Slug: "alpha", Path: root}

	first, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity: %v", err)
	}
	write("coverage/index.html", "new report")
	write("ui/coverage/index.html", "new ui report")
	outputsChanged, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity after report churn: %v", err)
	}
	if outputsChanged != first {
		t.Fatal("ignored coverage reports changed scenario build identity")
	}
	write("api/internal/coverage/check.go", "package coverage\nconst Value = 2\n")
	sourceChanged, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatalf("scenarioBuildIdentity after source edit: %v", err)
	}
	if sourceChanged == first {
		t.Fatal("authored Go source under a coverage package was omitted from build identity")
	}
}

func TestRegistryServingHealthIndependentOfSourceDrift(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{Slug: "alpha", Path: root}
	runner := &Runner{}

	if !runner.isRegistryRuntimeServingHealthy(item, registryRuntimeView{
		Authoritative: true,
		Instance:      scenarioruntime.Instance{BuildIdentity: "sha256:older"},
	}) {
		t.Fatal("source drift alone must preserve serving readiness")
	}
}

func TestScenarioBuildIdentityUsesDeclaredRuntimeDocsAndExcludedPaths(t *testing.T) {
	root := t.TempDir()
	operationalDocs := filepath.Join(root, "docs", "internal")
	if err := os.MkdirAll(operationalDocs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"REFRACTOR_PROGRESS.md": "checkpoint one",
		"OPERATOR_FEEDBACK.md":  "feedback one",
	} {
		if err := os.WriteFile(filepath.Join(operationalDocs, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	problemsPath := filepath.Join(root, "docs", "PROBLEMS.md")
	if err := os.WriteFile(problemsPath, []byte("issue ledger one"), 0o644); err != nil {
		t.Fatal(err)
	}
	runtimeDocPath := filepath.Join(root, "docs", "guide.md")
	if err := os.WriteFile(runtimeDocPath, []byte("runtime-served guide one"), 0o644); err != nil {
		t.Fatal(err)
	}
	testHelperPath := filepath.Join(root, "api", "internal", "testutil", "testutil.go")
	if err := os.MkdirAll(filepath.Dir(testHelperPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testHelperPath, []byte("test helper one"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(root, ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestBody := `{"build_identity":{"runtime_docs":["docs/guide.md"],"exclude_paths":["api/internal/testutil/testutil.go"]}}`
	if err := os.WriteFile(manifestPath, []byte(manifestBody), 0o644); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{Path: root, Slug: "browser-automation-studio", Manifest: scenario.ServiceManifest{
		BuildIdentity: scenario.BuildIdentityPolicy{
			RuntimeDocs:  []string{"docs/guide.md"},
			ExcludePaths: []string{"api/internal/testutil/testutil.go"},
		},
	}}

	first, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"REFRACTOR_PROGRESS.md": "checkpoint two",
		"OPERATOR_FEEDBACK.md":  "feedback two",
	} {
		if err := os.WriteFile(filepath.Join(operationalDocs, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(problemsPath, []byte("issue ledger two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testHelperPath, []byte("test helper two"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("operational documentation changed candidate identity: first=%q second=%q", first, second)
	}
	if err := os.WriteFile(runtimeDocPath, []byte("runtime-served guide two"), 0o644); err != nil {
		t.Fatal(err)
	}
	third, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatal(err)
	}
	if third == second {
		t.Fatal("runtime-served documentation did not change candidate identity")
	}
	if err := os.WriteFile(manifestPath, []byte(strings.Replace(manifestBody, "docs/guide.md", "docs/other.md", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	fourth, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatal(err)
	}
	if fourth == third {
		t.Fatal("service manifest policy change did not change candidate identity")
	}
}

func TestBuildIdentityRuntimeDocsRequireExistingDeclaredPaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{Path: root, Slug: "alpha", Manifest: scenario.ServiceManifest{
		BuildIdentity: scenario.BuildIdentityPolicy{RuntimeDocs: []string{"docs/missing.md"}},
	}}
	if _, err := scenarioBuildIdentity(item); err == nil || !strings.Contains(err.Error(), "declared runtime documentation") {
		t.Fatalf("scenarioBuildIdentity() error = %v, want missing declared document error", err)
	}
}

func TestBuildIdentityExclusionsRejectUnsafePaths(t *testing.T) {
	for _, candidate := range []string{"", ".", "../outside", "/absolute", "docs/**", ".vrooli/service.json", "docs\\..\\outside"} {
		t.Run(candidate, func(t *testing.T) {
			if _, err := buildIdentityExcludedPaths([]string{candidate}); err == nil {
				t.Fatalf("buildIdentityExcludedPaths(%q) succeeded, want error", candidate)
			}
		})
	}
}

func TestBuildIdentityRuntimeDocsRejectUnsafeOrConflictingPaths(t *testing.T) {
	excluded, err := buildIdentityExcludedPaths([]string{"docs/private"})
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{"", "docs", "docs/../outside.md", "docs/**", "/docs/guide.md", "docs/private/guide.md"} {
		t.Run(candidate, func(t *testing.T) {
			if _, err := buildIdentityRuntimeDocs([]string{candidate}, excluded); err == nil {
				t.Fatalf("buildIdentityRuntimeDocs(%q) succeeded, want error", candidate)
			}
		})
	}
	if _, err := buildIdentityRuntimeDocs([]string{"docs/guides", "docs/guides/setup.md"}, nil); err == nil {
		t.Fatal("overlapping runtime documentation paths were accepted")
	}
}

func TestProfileBuildIdentityExcludesInactiveProfileArtifacts(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := scenario.ServiceManifest{
		Components: map[string]scenario.Component{
			"api":     {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/audio-tools-api"}},
			"lab-api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/audio-tools-lab-api-{variant}"}},
		},
		Profiles: map[string]scenario.ComponentProfile{
			"default": {Components: []string{"api"}},
			"lab":     {Components: []string{"lab-api"}},
		},
	}
	item, err := (scenario.Scenario{Slug: "audio-tools", Path: root, Manifest: manifest}).SelectProfile("live")
	if err != nil {
		t.Fatalf("SelectProfile(live): %v", err)
	}
	outputs, err := scenarioGeneratedOutputs(item)
	if err != nil {
		t.Fatalf("scenarioGeneratedOutputs(): %v", err)
	}
	if _, ok := outputs["api/audio-tools-lab-api-live"]; !ok {
		t.Fatalf("inactive profile output missing from generated-output exclusions: %v", outputs)
	}
}

func TestPerComponentBuildIdentityRetainsAllGeneratedOutputs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "ui", "dist-live"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ui", "dist-live", "index.html"), []byte("generated UI"), 0o644); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{
		Slug: "demo",
		Path: root,
		Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
			"api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/demo-api-{variant}"}},
			"ui":  {Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui", Output: "ui/dist-{variant}/index.html"}},
		}},
	}
	fullIdentity, err := scenarioBuildIdentity(item)
	if err != nil {
		t.Fatal(err)
	}
	legacy := item
	legacy.Manifest.Components = map[string]scenario.Component{"api": item.Manifest.Components["api"]}
	legacyIdentity, err := scenarioBuildIdentity(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if legacyIdentity == fullIdentity {
		t.Fatal("fixture did not expose the generated UI output as a false authored input")
	}
	apiBuildItem := componentBuildItem(item, "api")
	if len(apiBuildItem.Manifest.Components) != 1 || len(apiBuildItem.ProfileComponents) != 2 {
		t.Fatalf("build descriptor lost its full component catalog: active=%d full=%d", len(apiBuildItem.Manifest.Components), len(apiBuildItem.ProfileComponents))
	}
	apiIdentity, err := scenarioBuildIdentity(apiBuildItem)
	if err != nil {
		t.Fatal(err)
	}
	if apiIdentity != fullIdentity {
		t.Fatalf("per-component identity = %s, full scenario identity = %s", apiIdentity, fullIdentity)
	}
}

func TestProfileBuildIdentityExcludesForeignVariantAndPublishedAssetTrees(t *testing.T) {
	root := t.TempDir()
	manifest := scenario.ServiceManifest{
		Components: map[string]scenario.Component{
			"api":     {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/audio-tools-api-{variant}"}},
			"lab-api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/audio-tools-lab-api-{variant}"}},
			"ui":      {Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui", Output: "ui/dist-{variant}/index.html"}},
			"lab-ui":  {Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui", Output: "ui/lab-dist-{variant}/index.html"}},
		},
		Profiles: map[string]scenario.ComponentProfile{
			"default": {Components: []string{"api", "ui"}},
			"lab":     {Components: []string{"lab-api", "lab-ui"}},
		},
	}
	item := scenario.Scenario{Slug: "audio-tools", Path: root, Manifest: manifest}
	identity := func(variant string) string {
		t.Helper()
		profile, err := item.SelectProfile(variant)
		if err != nil {
			t.Fatal(err)
		}
		hash, err := scenarioBuildIdentity(profile)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	writeFreshnessBuildInputFile(t, filepath.Join(root, "ui/src/main.ts"), "export const source = 1\n")
	before := identity("live")
	for _, path := range []string{
		"api/audio-tools-api-live", "api/audio-tools-lab-api-lab",
		"ui/dist-live/index.html", "ui/lab-dist-lab/index.html",
		"ui/dist-live/assets/application.js", "ui/lab-dist-lab/assets/application.js",
	} {
		writeFreshnessBuildInputFile(t, filepath.Join(root, path), "generated output")
	}
	for _, variant := range []string{"live", "lab"} {
		if got := identity(variant); got != before {
			t.Errorf("%s identity changed after publishing the two managed output trees: %s → %s", variant, before, got)
		}
	}
	writeFreshnessBuildInputFile(t, filepath.Join(root, "ui/src/main.ts"), "export const source = 2\n")
	if got := identity("live"); got == before || got != identity("lab") {
		t.Fatal("authored source edit failed to change both identities equally")
	}
}

// Independent Go builds capture immutable compiler inputs beside their source
// directories. The snapshots disappear when a sibling finishes its build.
func TestScenarioBuildIdentityIgnoresOnlySiblingCompilerSnapshots(t *testing.T) {
	root := t.TempDir()
	item := scenario.Scenario{Path: root, Slug: "alpha", Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
		"api":    {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/alpha-api"}},
		"worker": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "native/worker", Output: "native/alpha-worker"}},
	}}}
	input := func(relative string) {
		p := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("input"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	identity := func() string {
		id, err := scenarioBuildIdentity(item)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	input("api/main.go")
	current := identity()
	for _, generated := range []string{"vrooli-build-1624533503/packages/cli-core/go.mod", "native/vrooli-build-1/cmd/main.go"} {
		input(generated)
		if identity() != current {
			t.Errorf("compiler snapshot %q changed authored identity", generated)
		}
	}
	for _, authored := range []string{"ui/src/vrooli-build-1/main.go", "vrooli-build-notes/spec.go", "vrooli-build-99999999999/main.go", "native/worker/main.go"} {
		input(authored)
		next := identity()
		if next == current {
			t.Errorf("authored input %q absent from identity", authored)
		}
		current = next
	}
}

// Go components sharing a module can compile in parallel. A sibling's staged
// binary is present from the end of compilation until publication or rollback.
func TestScenarioBuildIdentityIgnoresActiveArtifactBundle(t *testing.T) {
	root := t.TempDir()
	item := scenario.Scenario{Path: root, Slug: "alpha", Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
		"api":    {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/alpha-api"}},
		"helper": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/alpha-helper"}},
	}}}
	id := func() string {
		t.Helper()
		s, err := scenarioBuildIdentity(item)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := id()
	target := filepath.Join(root, "api", "alpha-helper")
	bundle, err := stageArtifactBundle([]artifactStageTarget{{Path: target}})
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	staged, ok := bundle.StagedPath(target)
	if !ok {
		t.Fatal("expected staged target")
	}
	if err := os.WriteFile(staged, []byte("compiled"), 0700); err != nil {
		t.Fatal(err)
	}
	if id() != before {
		t.Error("unpublished sibling binary changed source identity")
	}
	for _, name := range []string{"api/.vrooli-artifact-stage-notes", "unrelated/.vrooli-artifact-stage-123"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		last := id()
		if err := os.WriteFile(filepath.Join(path, "main.go"), []byte("authored"), 0600); err != nil {
			t.Fatal(err)
		}
		if id() == last {
			t.Errorf("omitted authored path %q", name)
		}
	}
}
