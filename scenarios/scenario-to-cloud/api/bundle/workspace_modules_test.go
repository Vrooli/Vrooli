package bundle

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/domain"
)

// writeFileAt writes one fixture file, creating its parents.
func writeFileAt(t *testing.T, root, rel, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(rel), err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// closureFixture builds a repository whose only bundled scenario module
// requires a module it replaces with a filesystem path outside the bundle.
// This is the shape that made a release built from a closure dropping
// vrooli-bridge unbuildable on its target.
func closureFixture(t *testing.T) (string, MiniBundleSpec) {
	t.Helper()
	root := t.TempDir()
	writeFileAt(t, root, "go.mod", "module fixture\n\ngo 1.24.0\n")
	writeFileAt(t, root, "packages/lib/go.mod", "module fixture/lib\n\ngo 1.24.0\n")
	writeFileAt(t, root, "scenarios/app/api/go.mod", strings.Join([]string{
		"module fixture/app/api",
		"",
		"go 1.24.0",
		"",
		"require vrooli-bridge v0.0.0",
		"",
		"replace vrooli-bridge => ../../dep/api",
		"",
	}, "\n"))
	writeFileAt(t, root, "scenarios/dep/api/go.mod", "module vrooli-bridge\n\ngo 1.24.0\n")
	spec := MiniBundleSpec{
		IncludeRoots: []string{"go.mod", "packages", "scenarios/app"},
		Excludes:     []string{"**/node_modules/**"},
	}
	return root, spec
}

func TestWorkspaceModuleClosureRefusesAModuleTheBundleDoesNotShip(t *testing.T) {
	root, spec := closureFixture(t)

	err := VerifyWorkspaceModuleClosure(root, spec)
	if err == nil {
		t.Fatal("a workspace module replacing a path outside the bundle was accepted")
	}
	typed := apierrors.As(err)
	if typed.Code != apierrors.CodeManifestInvalid {
		t.Fatalf("code = %s, want %s", typed.Code, apierrors.CodeManifestInvalid)
	}
	// The refusal must name the missing module and the module that needs it.
	if !strings.Contains(typed.Message, "vrooli-bridge") {
		t.Fatalf("message does not name the missing module: %s", typed.Message)
	}
	missing, _ := typed.Details["missing_modules"].([]string)
	if len(missing) != 1 || missing[0] != "vrooli-bridge" {
		t.Fatalf("missing_modules = %v, want [vrooli-bridge]", missing)
	}
	gaps, _ := typed.Details["workspace_gaps"].([]workspaceClosureGap)
	if len(gaps) != 1 {
		t.Fatalf("workspace_gaps = %+v, want exactly one", gaps)
	}
	if gaps[0].Module != "scenarios/app/api" || gaps[0].Target != "../../dep/api" || gaps[0].Resolved != "scenarios/dep/api" || gaps[0].Line == 0 {
		t.Fatalf("gap does not identify the declaring module, target and line: %+v", gaps[0])
	}
}

func TestWorkspaceModuleClosureAcceptsABundledReplaceTarget(t *testing.T) {
	root, spec := closureFixture(t)
	spec.IncludeRoots = append(spec.IncludeRoots, "scenarios/dep")

	if err := VerifyWorkspaceModuleClosure(root, spec); err != nil {
		t.Fatalf("a bundled replace target was refused: %v", err)
	}
}

func TestWorkspaceModuleClosureRefusesAnExcludedReplaceTarget(t *testing.T) {
	root, spec := closureFixture(t)
	spec.IncludeRoots = append(spec.IncludeRoots, "scenarios/dep")
	// The root is included but the module inside it is excluded, so the target
	// still never reaches the bundle.
	spec.Excludes = append(spec.Excludes, "scenarios/dep/**")

	err := VerifyWorkspaceModuleClosure(root, spec)
	if err == nil {
		t.Fatal("a replace target excluded from the bundle was accepted")
	}
	gaps, _ := apierrors.As(err).Details["workspace_gaps"].([]workspaceClosureGap)
	if len(gaps) != 1 || !strings.Contains(gaps[0].Reason, "outside the bundle") {
		t.Fatalf("refusal does not explain the exclusion: %+v", gaps)
	}
}

func TestWorkspaceModuleClosureRefusesAMissingReplaceTarget(t *testing.T) {
	root, spec := closureFixture(t)
	if err := os.RemoveAll(filepath.Join(root, "scenarios", "dep")); err != nil {
		t.Fatal(err)
	}

	err := VerifyWorkspaceModuleClosure(root, spec)
	if err == nil {
		t.Fatal("a replace target absent from the repository was accepted")
	}
	gaps, _ := apierrors.As(err).Details["workspace_gaps"].([]workspaceClosureGap)
	if len(gaps) != 1 || !strings.Contains(gaps[0].Reason, "does not exist in the repository") {
		t.Fatalf("refusal does not explain the missing directory: %+v", gaps)
	}
}

func TestWorkspaceModuleClosureRefusesAReplaceTargetThatLeavesTheRepository(t *testing.T) {
	root := t.TempDir()
	writeFileAt(t, root, "go.mod", "module fixture\n\ngo 1.24.0\n")
	writeFileAt(t, root, "scenarios/app/api/go.mod", "module fixture/app/api\n\ngo 1.24.0\n\nreplace vrooli-bridge => ../../../../elsewhere\n")
	spec := MiniBundleSpec{IncludeRoots: []string{"go.mod", "scenarios/app"}}

	err := VerifyWorkspaceModuleClosure(root, spec)
	if err == nil {
		t.Fatal("a replace target escaping the repository was accepted")
	}
	gaps, _ := apierrors.As(err).Details["workspace_gaps"].([]workspaceClosureGap)
	if len(gaps) != 1 || !strings.Contains(gaps[0].Reason, "outside the repository") {
		t.Fatalf("refusal does not explain the escape: %+v", gaps)
	}
}

func TestParseLocalReplacesReadsEveryForm(t *testing.T) {
	contents := strings.Join([]string{
		"module fixture",
		"",
		"replace github.com/vrooli/api-core => ../../../packages/api-core",
		"replace github.com/vrooli/pinned v1.2.3 => github.com/vrooli/pinned v1.2.4 // module form, not a path",
		"replace (",
		"\tvrooli-bridge => ../../vrooli-bridge/api",
		"\tgithub.com/vrooli/other => ./local/other",
		")",
		"",
		"// replace commented => ./never",
	}, "\n")

	got := parseLocalReplaces(contents)
	want := []moduleReplace{
		{Module: "github.com/vrooli/api-core", Target: "../../../packages/api-core", Line: 3},
		{Module: "vrooli-bridge", Target: "../../vrooli-bridge/api", Line: 6},
		{Module: "github.com/vrooli/other", Target: "./local/other", Line: 7},
	}
	if len(got) != len(want) {
		t.Fatalf("parsed %d replaces (%+v), want %d", len(got), got, len(want))
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("replace %d = %+v, want %+v", index, got[index], want[index])
		}
	}
}

func TestBundleIncludesDirHonoursRootsAndExcludes(t *testing.T) {
	spec := MiniBundleSpec{IncludeRoots: []string{"go.mod", "packages", "scenarios/app"}, Excludes: []string{"scenarios/app/ui/**"}}
	cases := []struct {
		path string
		want bool
	}{
		{"packages/api-core", true},
		{"scenarios/app", true},
		{"scenarios/app/api", true},
		{"scenarios/app/ui", false},
		{"scenarios/other", false},
		{"..", false},
		{"../outside", false},
	}
	for _, testCase := range cases {
		if got := bundleIncludesDir(spec, testCase.path); got != testCase.want {
			t.Fatalf("bundleIncludesDir(%q) = %t, want %t", testCase.path, got, testCase.want)
		}
	}
}

// TestLandingPageBusinessSuiteClosureIsABuildableWorkspace is the regression
// test for the defect that blocked the vrooli.com release: HEAD's cloud
// manifest dropped vrooli-bridge from the bundle while the landing-page API
// module still replaced it with ../../vrooli-bridge/api, so every Go build in
// the staged release failed on the target. It reads the repository's real
// manifest and asserts the assembled workspace ships every replace target.
func TestLandingPageBusinessSuiteClosureIsABuildableWorkspace(t *testing.T) {
	repoRoot, err := FindRepoRootFromCWD()
	if err != nil {
		t.Skipf("repository root unavailable: %v", err)
	}
	manifestPath := filepath.Join(repoRoot, "scenarios", "landing-page-business-suite", "cloud-manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Skipf("scenario manifest unavailable: %v", err)
	}
	var manifest domain.CloudManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode %s: %v", manifestPath, err)
	}
	spec, err := MiniVrooliBundleSpec(repoRoot, manifest)
	if err != nil {
		var typed *apierrors.Error
		if errors.As(err, &typed) {
			t.Fatalf("the landing-page bundle closure is not a buildable Go workspace: %v", err)
		}
		t.Fatalf("assemble landing-page bundle spec: %v", err)
	}
	if err := VerifyWorkspaceModuleClosure(repoRoot, spec); err != nil {
		t.Fatalf("the landing-page bundle closure is not a buildable Go workspace: %v", err)
	}
	// The module the defect dropped must actually be in the closure, or the
	// test would pass on a manifest that removes the replace instead of
	// shipping the module.
	bundled := false
	for _, root := range spec.IncludeRoots {
		if root == "scenarios/vrooli-bridge" {
			bundled = true
		}
	}
	if !bundled {
		t.Fatalf("scenarios/vrooli-bridge is not in the bundle closure; include roots are %v", spec.IncludeRoots)
	}
}
