package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/packagegov"
	packagefixture "github.com/vrooli/vrooli/internal/packagegov/packagegovtest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

func TestScenarioSetupPreflightsRepositoryGeneratedOwners(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	packagefixture.WritePackageManifest(t, fixture.Root, "generated-fixture", packagefixture.PackageManifest(
		"generated-fixture",
		packagefixture.WithPackageKind(packagegov.KindSchemaOrContract),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "fixture"}),
		packagefixture.WithPackageGenerateCommands(packagegov.CommandSpec{
			Name:    "generate",
			Run:     []string{"sh", "-c", "mkdir -p gen && printf generated > gen/value.txt"},
			Inputs:  []string{"source.txt"},
			Outputs: []string{"gen/**"},
		}),
	))
	if err := os.WriteFile(filepath.Join(fixture.Root, "packages", "generated-fixture", "source.txt"), []byte("source"), 0o644); err != nil {
		t.Fatal(err)
	}

	runner := &Runner{
		Root:      fixture.Root,
		Home:      fixture.Home,
		Out:       io.Discard,
		Err:       io.Discard,
		Verbosity: VerbosityQuiet,
	}
	item := scenario.Scenario{
		Slug: "fixture",
		Path: fixture.Root,
		Manifest: scenario.ServiceManifest{
			Service: scenario.ServiceMetadata{Name: "fixture"},
			Lifecycle: scenario.Lifecycle{Setup: scenario.Phase{Steps: []scenario.PhaseStep{{
				Name: "noop",
				Exec: []string{"sh", "-c", "true"},
			}}}},
		},
	}
	if _, err := runner.ExecutePhaseDetailed(item, phasesSetup, nil, io.Discard, io.Discard); err != nil {
		t.Fatalf("ExecutePhaseDetailed: %v", err)
	}
	output := filepath.Join(fixture.Root, "packages", "generated-fixture", "gen", "value.txt")
	contents, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("generated output missing: %v", err)
	}
	if string(contents) != "generated" {
		t.Fatalf("generated output = %q, want generated", contents)
	}
}

func TestScenarioSetupRejectsGeneratedOwnerWithoutLifecycle(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	packagefixture.WritePackageManifest(t, fixture.Root, "unowned-generated-fixture", packagefixture.PackageManifest(
		"unowned-generated-fixture",
		packagefixture.WithPackageKind(packagegov.KindSchemaOrContract),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "fixture"}),
	))

	runner := &Runner{
		Root:      fixture.Root,
		Home:      fixture.Home,
		Out:       io.Discard,
		Err:       io.Discard,
		Verbosity: VerbosityQuiet,
	}
	item := scenario.Scenario{
		Slug: "fixture",
		Path: fixture.Root,
		Manifest: scenario.ServiceManifest{
			Service: scenario.ServiceMetadata{Name: "fixture"},
			Lifecycle: scenario.Lifecycle{Setup: scenario.Phase{Steps: []scenario.PhaseStep{{
				Name: "noop",
				Exec: []string{"sh", "-c", "true"},
			}}}},
		},
	}

	_, err := runner.ExecutePhaseDetailed(item, phasesSetup, nil, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected generated owner without lifecycle to fail closed")
	}
	var provisioningErr *SharedPackageProvisioningError
	if !errors.As(err, &provisioningErr) {
		t.Fatalf("error = %v, want SharedPackageProvisioningError", err)
	}
	if provisioningErr.Code != "missing-generator-contract" {
		t.Fatalf("error code = %q, want missing-generator-contract", provisioningErr.Code)
	}
}

func TestProvisionGeneratedPackagesHonorsRequiredOwnerOrder(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	packagefixture.WritePackageManifest(t, fixture.Root, "owner-b", packagefixture.PackageManifest(
		"owner-b",
		packagefixture.WithPackageKind(packagegov.KindSchemaOrContract),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "b-output"}),
		packagefixture.WithPackageGenerateCommands(packagegov.CommandSpec{
			Name:    "generate",
			Run:     []string{"sh", "-c", "printf b > b.marker"},
			Outputs: []string{"b.marker"},
		}),
	))
	packagefixture.WritePackageManifest(t, fixture.Root, "owner-a", packagefixture.PackageManifest(
		"owner-a",
		packagefixture.WithPackageKind(packagegov.KindSchemaOrContract),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "a-output"}),
		packagefixture.WithPackageLifecycle(packagegov.LifecyclePolicy{
			Requires: []string{"owner-b"},
			Generate: []packagegov.CommandSpec{{
				Name:    "generate",
				Run:     []string{"sh", "-c", "test -f ../owner-b/b.marker && printf a > a.marker"},
				Outputs: []string{"a.marker"},
			}},
		}),
	))

	if err := ProvisionGeneratedPackages(fixture.Root, fixture.Home, io.Discard, io.Discard); err != nil {
		t.Fatalf("ProvisionGeneratedPackages: %v", err)
	}
	for _, path := range []string{
		filepath.Join(fixture.Root, "packages", "owner-b", "b.marker"),
		filepath.Join(fixture.Root, "packages", "owner-a", "a.marker"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("generated output %s missing: %v", path, err)
		}
	}
}

func TestProvisionGeneratedPackagesIncludesBuildOwnedGeneratedOutputs(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	packagefixture.WritePackageManifest(t, fixture.Root, "build-owner", packagefixture.PackageManifest(
		"build-owner",
		packagefixture.WithPackageKind(packagegov.KindJSRuntime),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "runtime"}),
		packagefixture.WithPackageBuildCommands(packagegov.CommandSpec{
			Name:    "build",
			Run:     []string{"sh", "-c", "mkdir -p dist && printf built > dist/runtime.js"},
			Outputs: []string{"dist/**"},
		}),
	))

	if err := ProvisionGeneratedPackages(fixture.Root, fixture.Home, io.Discard, io.Discard); err != nil {
		t.Fatalf("ProvisionGeneratedPackages: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.Root, "packages", "build-owner", "dist", "runtime.js")); err != nil {
		t.Fatalf("build-owned generated output missing: %v", err)
	}
}

func TestProtoArtifactSelectionUsesDeclaredOwnerContract(t *testing.T) {
	withoutSelection := sharedPackageDependency{
		Name: "proto",
		Generation: []packagegov.CommandSpec{{
			Name: "generate",
			Run:  []string{"true"},
		}},
	}
	if dependencyUsesProtoArtifact(withoutSelection) {
		t.Fatal("a package named proto without the canonical artifact selection must not require a runtime snapshot")
	}

	withSelection := withoutSelection
	withSelection.Generation = []packagegov.CommandSpec{{
		Name:              "generate",
		Run:               []string{"true"},
		ArtifactSelection: protoArtifactSelection,
	}}
	if !dependencyUsesProtoArtifact(withSelection) {
		t.Fatal("the canonical artifact selection must identify the Proto owner")
	}
}

func TestSharedPackageDependenciesDeriveGovernedFileDependencies(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dependencies, err := sharedPackageDependencies(repoRoot, filepath.Join(repoRoot, "scenarios", "test-genie", "ui", "package.json"))
	if err != nil {
		t.Fatalf("sharedPackageDependencies: %v", err)
	}
	var names []string
	for _, dependency := range dependencies {
		names = append(names, dependency.Name)
	}
	if got := strings.Join(names, ","); got != "@vrooli/api-base,@vrooli/iframe-bridge,@vrooli/proto-types,@vrooli/react-component-library,@vrooli/ui-selectors" {
		t.Fatalf("governed file dependencies = %q", got)
	}
}

// The component library type-checks against the compiled browser audio and
// notification declarations. A clean repository build starts with the library
// alone. A consumer may also request one of those dependencies directly.
func TestSharedPackageRequirementsProvisionBeforeTheirDependents(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	library, err := requiredSharedPackage(repoRoot, "react-component-library")
	if err != nil {
		t.Fatal(err)
	}
	api, err := requiredSharedPackage(repoRoot, "api-base")
	if err != nil {
		t.Fatal(err)
	}
	for _, direct := range [][]sharedPackageDependency{{library}, {library, api}} {
		ordered, err := withRequiredPackages(repoRoot, direct)
		if err != nil {
			t.Fatal(err)
		}
		index := make(map[string]int, len(ordered))
		for i, dependency := range ordered {
			if _, dup := index[dependency.Name]; dup {
				t.Fatalf("%s is provisioned twice", dependency.Name)
			}
			index[dependency.Name] = i
		}
		for _, required := range []string{"@vrooli/audio-capture-browser", "@vrooli/api-base"} {
			if i, ok := index[required]; !ok || i >= index[library.Name] {
				t.Fatalf("order = %v; want %s before %s", index, required, library.Name)
			}
		}
	}
}

// helper: digest of the current declared-output path set.
func outputsDigestFor(t *testing.T, root string, patterns []string) string {
	t.Helper()
	outputs, err := declaredOutputFiles(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	return sharedPackageOutputsListDigest(root, outputs)
}

// helper: a package with one source and one generated output.
func writeSharedPackageFixture(t *testing.T, root, sourceBody, outputBody string) (string, string) {
	t.Helper()
	source := filepath.Join(root, "src", "index.ts")
	output := filepath.Join(root, "dist", "index.js")
	for _, dir := range []string{filepath.Dir(source), filepath.Dir(output)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(source, []byte(sourceBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte(outputBody), 0o644); err != nil {
		t.Fatal(err)
	}
	return source, output
}

func TestSharedPackageOutputsFreshTracksSourceContent(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	patterns := []string{"dist/**"}
	source, _ := writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")

	// Nothing recorded yet: the outputs exist but nothing vouches for them.
	fresh, err := sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("outputs with no recorded stamp must not be reported fresh")
	}

	digest, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	stampPath, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSharedPackageStamp(stampPath, "@vrooli/example", "build", digest, outputsDigestFor(t, root, patterns)); err != nil {
		t.Fatal(err)
	}

	fresh, err = sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if !fresh {
		t.Fatal("unchanged sources with a recorded stamp must be fresh")
	}

	// A source edit must invalidate, whatever the mtimes say.
	if err := os.WriteFile(source, []byte("export const value = 2;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh, err = sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("changed source content must invalidate freshness")
	}
}

func TestProvisionSharedPackageLogsFreshnessCheckDuration(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	patterns := []string{"dist/**"}
	writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")
	digest, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	stampPath, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSharedPackageStamp(stampPath, "@vrooli/example", "build", digest, outputsDigestFor(t, root, patterns)); err != nil {
		t.Fatal(err)
	}

	dependency := sharedPackageDependency{
		Name: "@vrooli/example",
		Root: root,
		Build: []packagegov.CommandSpec{{
			Name:    "build",
			Run:     []string{"this-command-must-not-run"},
			Outputs: patterns,
		}},
	}
	var log bytes.Buffer
	if err := provisionSharedPackageWithOptions(dependency, &log, &log, sharedPackageProvisionOptions{Context: context.Background(), Home: home}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), `shared-package-freshness event=checked package="@vrooli/example" command="build" fresh=true elapsed_ms=`) {
		t.Fatalf("freshness timing missing from lifecycle log: %s", log.String())
	}
}

// TestSharedPackageOutputsFreshIgnoresFrozenOutputMtime pins the production
// bug this gate replaced. A content-addressed publish leaves an unchanged
// output's mtime far in the past; under the previous mtime comparison that one
// frozen file reported the whole package stale forever, so every scenario
// start paid a full regeneration.
func TestSharedPackageOutputsFreshIgnoresFrozenOutputMtime(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	patterns := []string{"dist/**"}
	_, output := writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")

	// A marker file whose bytes never change, so publish never rewrites it.
	marker := filepath.Join(root, "dist", "py.typed")
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	digest, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	stampPath, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSharedPackageStamp(stampPath, "@vrooli/example", "build", digest, outputsDigestFor(t, root, patterns)); err != nil {
		t.Fatal(err)
	}

	// Age both outputs well past every source. mtime says "stale"; content
	// says "unchanged", and content is what must win.
	ancient := time.Now().Add(-30 * 24 * time.Hour)
	for _, file := range []string{output, marker} {
		if err := os.Chtimes(file, ancient, ancient); err != nil {
			t.Fatal(err)
		}
	}

	fresh, err := sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if !fresh {
		t.Fatal("an output older than its sources must still be fresh when sources are unchanged")
	}
}

// A stamp must not vouch for outputs that are no longer on disk.
func TestSharedPackageOutputsFreshRequiresOutputsToExist(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	patterns := []string{"dist/**"}
	_, output := writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")

	digest, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	stampPath, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSharedPackageStamp(stampPath, "@vrooli/example", "build", digest, outputsDigestFor(t, root, patterns)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(output); err != nil {
		t.Fatal(err)
	}

	fresh, err := sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("missing outputs must never be reported fresh")
	}
}

// Without a runtime home there is nowhere to record a stamp, so the gate must
// fail closed rather than assume freshness.
func TestSharedPackageOutputsFreshFailsClosedWithoutHome(t *testing.T) {
	root := t.TempDir()
	writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")
	fresh, err := sharedPackageOutputsFresh("", root, "build", []string{"dist/**"})
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("no runtime home must mean not fresh")
	}
}

// The digest must ignore the generated tree; otherwise generating would always
// invalidate the very stamp it just wrote.
func TestSharedPackageSourceDigestExcludesDeclaredOutputs(t *testing.T) {
	root := t.TempDir()
	patterns := []string{"dist/**"}
	_, output := writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")

	before, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("export const value = 999;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("changing a declared output must not change the source digest")
	}
}

// Renaming a source file changes the inputs even when total bytes are equal.
func TestSharedPackageSourceDigestIsPathSensitive(t *testing.T) {
	root := t.TempDir()
	patterns := []string{"dist/**"}
	source, _ := writeSharedPackageFixture(t, root, "export const value = 1;\n", "out\n")

	before, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(source, filepath.Join(filepath.Dir(source), "renamed.ts")); err != nil {
		t.Fatal(err)
	}
	after, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("renaming a source must change the source digest")
	}
}

func TestSharedPackageOutputsFreshTracksSelectedArtifactPointer(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	patterns := []string{"dist/**"}
	writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")
	selectionRoot := filepath.Join(home, ".vrooli", "artifacts", "react-component-library")
	if err := os.MkdirAll(selectionRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	selectionPath := filepath.Join(selectionRoot, "current.json")
	if err := os.WriteFile(selectionPath, []byte(`{"id":"sha256:one"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	commandInputs := [][]string{nil, nil, {"@vrooli/react-component-library"}}
	digest, err := sharedPackageSourceDigestWithHome(home, root, patterns, commandInputs...)
	if err != nil {
		t.Fatal(err)
	}
	stampPath, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSharedPackageStamp(stampPath, "@vrooli/react-component-library", "build", digest, outputsDigestFor(t, root, patterns)); err != nil {
		t.Fatal(err)
	}
	fresh, err := sharedPackageOutputsFresh(home, root, "build", patterns, commandInputs...)
	if err != nil || !fresh {
		t.Fatalf("unchanged selected artifact should be fresh: fresh=%v err=%v", fresh, err)
	}
	draftRoot := filepath.Join(filepath.Dir(root), "draft-catalog")
	if err := os.MkdirAll(draftRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(draftRoot, "unpublished-component.tsx"), []byte("broken draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh, err = sharedPackageOutputsFresh(home, root, "build", patterns, commandInputs...)
	if err != nil || !fresh {
		t.Fatalf("unrelated external draft should not invalidate selected artifact: fresh=%v err=%v", fresh, err)
	}
	if err := os.WriteFile(selectionPath, []byte(`{"id":"sha256:two"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh, err = sharedPackageOutputsFresh(home, root, "build", patterns, commandInputs...)
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("changed selected artifact pointer must invalidate package freshness")
	}
}

// A stamp recorded under an older hashing scheme must not be trusted.
func TestSharedPackageOutputsFreshRejectsStaleStampVersion(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	patterns := []string{"dist/**"}
	writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")

	digest, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	stampPath, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSharedPackageStamp(stampPath, "@vrooli/example", "build", digest, outputsDigestFor(t, root, patterns)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(stampPath)
	if err != nil {
		t.Fatal(err)
	}
	current := fmt.Sprintf(`"version":%d`, sharedPackageStampVersion)
	downgraded := strings.Replace(string(raw), current, `"version":0`, 1)
	if downgraded == string(raw) {
		t.Fatalf("could not downgrade stamp version in %s", raw)
	}
	if err := os.WriteFile(stampPath, []byte(downgraded), 0o644); err != nil {
		t.Fatal(err)
	}

	fresh, err := sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("a stamp from an older version must not be trusted")
	}
}

// Two commands in one package must not share a stamp.
func TestSharedPackageStampPathIsPerCommand(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	generate, err := sharedPackageStampPath(home, root, "generate")
	if err != nil {
		t.Fatal(err)
	}
	build, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if generate == build {
		t.Fatal("stamp paths for different commands must differ")
	}
}

func TestProvisionSharedPackageReportsMissingDeclaredOutput(t *testing.T) {
	dependency := sharedPackageDependency{
		Name:  "@vrooli/example",
		Root:  t.TempDir(),
		Build: []packagegov.CommandSpec{{Name: "build", Run: []string{"sh", "-c", "true"}, Outputs: []string{"dist/**"}}},
	}
	err := provisionSharedPackage(dependency, os.Stdout, os.Stdout)
	var provisioningErr *SharedPackageProvisioningError
	if !errors.As(err, &provisioningErr) {
		t.Fatalf("error = %v, want SharedPackageProvisioningError", err)
	}
	if !strings.Contains(provisioningErr.Error(), "@vrooli/example") || !strings.Contains(provisioningErr.Error(), "sh -c true") {
		t.Fatalf("error = %v, want package and command", provisioningErr)
	}
}

func TestProvisionSharedPackageRejectsSourceChangedDuringBuild(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	source := filepath.Join(root, "source.ts")
	if err := os.WriteFile(source, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	dependency := sharedPackageDependency{
		Name: "@vrooli/example",
		Root: root,
		Build: []packagegov.CommandSpec{{
			Name:    "build",
			Run:     []string{"sh", "-c", `mkdir -p dist; printf candidate > dist/index.js; printf after > source.ts`},
			Outputs: []string{"dist/**"},
		}},
	}
	var log bytes.Buffer
	err := provisionSharedPackageWithOptions(dependency, &log, &log, sharedPackageProvisionOptions{Home: home})
	var provisioningErr *SharedPackageProvisioningError
	if !errors.As(err, &provisioningErr) {
		t.Fatalf("error = %v, want SharedPackageProvisioningError", err)
	}
	if provisioningErr.Code != "source-changed-during-build" {
		t.Fatalf("error code = %q, want source-changed-during-build: %v", provisioningErr.Code, err)
	}
	if !strings.Contains(err.Error(), "Retry after package edits settle") {
		t.Fatalf("error = %v, want actionable retry message", err)
	}
	if !strings.Contains(err.Error(), "1 changed: source.ts (modified)") {
		t.Fatalf("error = %v, want it to name the file that changed", err)
	}
	if !strings.Contains(log.String(), `event=source-changed`) || !strings.Contains(log.String(), `changed="1 changed: source.ts (modified)"`) {
		t.Fatalf("lifecycle log lacks the source-change event naming the file:\n%s", log.String())
	}
	fresh, freshnessErr := sharedPackageOutputsFresh(home, root, "build", []string{"dist/**"})
	if freshnessErr != nil {
		t.Fatal(freshnessErr)
	}
	if fresh {
		t.Fatal("outputs built while sources changed must not be marked fresh")
	}
}

func TestSourceSnapshotNamesWhatChanged(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() sharedPackageSourceSnapshot {
		t.Helper()
		got, err := sharedPackageSourceSnapshotWithHome("", root, nil)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	write("kept.ts", "same")
	write("edited.ts", "before")
	write("gone.ts", "x")
	before := snapshot()

	if got := snapshot().changedSince(before); len(got) != 0 {
		t.Fatalf("nothing changed, got %v", got)
	}
	write("edited.ts", "after")
	write("new.ts", "n")
	if err := os.Remove(filepath.Join(root, "gone.ts")); err != nil {
		t.Fatal(err)
	}
	got := snapshot().changedSince(before)
	want := []string{"edited.ts (modified)", "gone.ts (removed)", "new.ts (added)"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("changed = %v, want %v", got, want)
	}
	if digest, _ := sharedPackageSourceDigest(root, nil); digest != snapshot().Digest {
		t.Fatal("the snapshot digest must equal the plain digest so existing freshness stamps stay valid")
	}
}

func TestSummarizeChangedFilesNamesTheFirstFewAndCountsTheRest(t *testing.T) {
	var changed []string
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		changed = append(changed, name+".ts (modified)")
	}
	got := summarizeChangedFiles(changed)
	if got != "7 changed: a.ts (modified), b.ts (modified), c.ts (modified), d.ts (modified), e.ts (modified), and 2 more" {
		t.Fatalf("summary = %q", got)
	}
	if got := summarizeChangedFiles(nil); !strings.Contains(got, "no file differs by content") {
		t.Fatalf("an empty change list must still explain itself: %q", got)
	}
}

// A build that materializes a manifest over the package root's own
// package.json (the React Component Library publishes its exports map there)
// reads it as an input and rewrites it as an output. Declaring it an output
// keeps that rewrite from reading as a concurrent source edit, while a real edit
// to another file during the same build is still refused.
func TestProvisionSharedPackageAcceptsADeclaredMaterializedManifest(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	for name, content := range map[string]string{"package.json": `{"exports":{}}`, "source.ts": "before"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outputs := []string{"dist/**", "package.json"}
	dependency := func(script string) sharedPackageDependency {
		return sharedPackageDependency{Name: "@vrooli/example", Root: root, Build: []packagegov.CommandSpec{{
			Name: "build", Run: []string{"sh", "-c", script}, Outputs: outputs,
		}}}
	}
	var log bytes.Buffer

	err := provisionSharedPackageWithOptions(dependency(`mkdir -p dist; printf candidate > dist/index.js; printf '{"exports":{"./a":"./dist/a.js"}}' > package.json`), &log, &log, sharedPackageProvisionOptions{Home: home})
	if err != nil {
		t.Fatalf("a build rewriting its declared package.json was refused: %v\n%s", err, log.String())
	}
	if fresh, err := sharedPackageOutputsFresh(home, root, "build", outputs); err != nil || !fresh {
		t.Fatalf("fresh = %v, %v; the build's own package.json rewrite must not make its outputs stale", fresh, err)
	}
	// Declaring it as the build's output must not hide it from other commands:
	// an install command that does not list it still sees a package.json edit.
	installOutputs := []string{"node_modules/.modules.yaml"}
	installBefore, err := sharedPackageSourceDigestWithHome(home, root, installOutputs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"dependencies":{"x":"1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if installAfter, err := sharedPackageSourceDigestWithHome(home, root, installOutputs); err != nil || installAfter == installBefore {
		t.Fatalf("install digest unchanged by a package.json edit (err %v)", err)
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"exports":{"./a":"./dist/a.js"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "source.ts"), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = provisionSharedPackageWithOptions(dependency(`printf changed > source.ts; printf '{"exports":{"./b":"./dist/b.js"}}' > package.json`), &log, &log, sharedPackageProvisionOptions{Home: home, Context: context.Background()})
	var provisioningErr *SharedPackageProvisioningError
	if !errors.As(err, &provisioningErr) || provisioningErr.Code != "source-changed-during-build" {
		t.Fatalf("a real source edit during the build must still be refused: %v", err)
	}
}

// A step that declares an artifact selection publishes and selects an artifact as
// its own output (protogen generate, the component library build). The
// selection moving while it ran is its doing, not a concurrent edit: the first
// build after a proto change used to be refused with "1 changed: artifact
// selection" and pass only on the retry.
func TestProvisionSharedPackageAcceptsTheSelectionItsOwnBuildMoved(t *testing.T) {
	home, root, store := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("VROOLI_RCL_ARTIFACT_ROOT", store)
	if err := os.WriteFile(filepath.Join(store, "current.json"), []byte(`{"id":"before"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "source.ts"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	outputs := []string{"dist/**"}
	dependency := func(script string) sharedPackageDependency {
		return sharedPackageDependency{Name: "@vrooli/example", Root: root, Build: []packagegov.CommandSpec{{
			Name: "build", Run: []string{"sh", "-c", script}, Outputs: outputs, ArtifactSelection: "@vrooli/example",
		}}}
	}
	selectNew := `printf '{"id":"after"}' > ` + filepath.Join(store, "current.json")
	var log bytes.Buffer

	err := provisionSharedPackageWithOptions(dependency(`mkdir -p dist; printf built > dist/index.js; `+selectNew), &log, &log, sharedPackageProvisionOptions{Home: home})
	if err != nil {
		t.Fatalf("a build that selected its own artifact was refused: %v\n%s", err, log.String())
	}
	if !strings.Contains(log.String(), "event=selection-moved") {
		t.Fatalf("the log must record that the build moved the selection:\n%s", log.String())
	}
	if fresh, err := sharedPackageOutputsFresh(home, root, "build", outputs, nil, nil, []string{"@vrooli/example"}); err != nil || !fresh {
		t.Fatalf("fresh = %v, %v; freshness must be recorded against the selection the build made, or every build repeats", fresh, err)
	}

	// The same selection move with a source edit in the window is still refused,
	// and names the file.
	if err := os.WriteFile(filepath.Join(root, "source.ts"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = provisionSharedPackageWithOptions(dependency(`printf edited > source.ts; printf '{"id":"third"}' > `+filepath.Join(store, "current.json")), &log, &log, sharedPackageProvisionOptions{Home: home, Context: context.Background()})
	var provisioningErr *SharedPackageProvisioningError
	if !errors.As(err, &provisioningErr) || provisioningErr.Code != "source-changed-during-build" || !strings.Contains(err.Error(), "source.ts (modified)") {
		t.Fatalf("a source edit during the build must still be refused, naming the file: %v", err)
	}
}

func TestProvisionSelectedProtoArtifactDoesNotRunMutableSourceGeneration(t *testing.T) {
	// Exercise the scenario's explicit selection even when the launch process
	// points at a different artifact store.
	t.Setenv(protoArtifactRootEnv, t.TempDir())
	home := t.TempDir()
	artifactRoot := protogen.DefaultArtifactRoot(home)
	packageRoot := t.TempDir()
	generated := filepath.Join(t.TempDir(), "generated")
	output := filepath.Join(generated, "typescript", "demo", "demo.ts")
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("export const selected = true;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	metadata, err := protogen.BuildArtifactMetadata(generated, "sha256:source", "sha256:generator", []string{"schemas/demo/v1/demo.proto"}, []string{"demo"}, "")
	if err != nil {
		t.Fatal(err)
	}
	store, err := protogen.NewArtifactStore(artifactRoot)
	if err != nil {
		t.Fatal(err)
	}
	published, err := store.Publish(context.Background(), protogen.Candidate{Metadata: metadata, SourceRoot: generated})
	if err != nil {
		t.Fatal(err)
	}
	dependency := sharedPackageDependency{Name: "proto", Root: packageRoot, Generation: []packagegov.CommandSpec{{Name: "generate", Run: []string{"this-command-must-not-run"}, Outputs: []string{"gen/**"}, ArtifactSelection: protoArtifactSelection}}}
	var log bytes.Buffer
	options := sharedPackageProvisionOptions{
		Context:  context.Background(),
		Home:     home,
		Scenario: "command-center",
		Env:      []string{protoArtifactRootEnv + "=" + artifactRoot},
	}
	if err := provisionSharedPackageWithOptions(dependency, &log, &log, options); err != nil {
		t.Fatal(err)
	}
	selected, err := os.ReadFile(filepath.Join(packageRoot, "gen", "typescript", "demo", "demo.ts"))
	if err != nil {
		t.Fatalf("read selected Proto output: %v\n%s", err, log.String())
	}
	if string(selected) != "export const selected = true;\n" {
		t.Fatalf("materialized Proto output = %q", selected)
	}
	if !strings.Contains(log.String(), fmt.Sprintf(`proto-artifact event=selected artifact_id=%q`, published.ArtifactID)) {
		t.Fatalf("selection event missing from lifecycle log: %s", log.String())
	}
	if !strings.Contains(log.String(), "resolve_ms=") || !strings.Contains(log.String(), "materialize_ms=") {
		t.Fatalf("Proto timings missing from lifecycle log: %s", log.String())
	}
}

func TestProvisionSharedPackagePromotesRuntimeDegradedEvidence(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	var log bytes.Buffer
	dependency := sharedPackageDependency{
		Name: "@vrooli/react-component-library",
		Root: root,
		Build: []packagegov.CommandSpec{{
			Name:    "build",
			Run:     []string{"sh", "-c", `mkdir -p dist; printf built > dist/index.js; printf '%s\n' '{"built":"@vrooli/react-component-library","status":"degraded","reason":"candidate compile failed","candidate":"candidate:test","selectedArtifact":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","compatibility":"verified"}'`},
			Outputs: []string{"dist/**"},
		}},
	}
	var output bytes.Buffer
	if err := provisionSharedPackageWithOptions(dependency, &output, &log, sharedPackageProvisionOptions{Home: home}); err != nil {
		t.Fatalf("provision shared package: %v", err)
	}
	if !strings.Contains(log.String(), `shared-package-runtime event=status package="@vrooli/react-component-library" status="degraded"`) {
		t.Fatalf("lifecycle log did not promote degraded evidence:\n%s", log.String())
	}
	if !strings.Contains(log.String(), `candidate="candidate:test"`) || !strings.Contains(log.String(), `selected_artifact="sha256:aaaaaaaa`) {
		t.Fatalf("lifecycle log omitted artifact identities:\n%s", log.String())
	}
	fresh, err := sharedPackageOutputsFresh(home, root, "build", []string{"dist/**"})
	if err != nil || fresh {
		t.Fatalf("degraded consumer fallback became shared freshness: fresh=%t err=%v", fresh, err)
	}
}

func TestProvisionSourceOnlySharedPackageIsNoop(t *testing.T) {
	dependency := sharedPackageDependency{Name: "@vrooli/source-only", Root: t.TempDir()}
	if err := provisionSharedPackage(dependency, os.Stdout, os.Stdout); err != nil {
		t.Fatalf("source-only package should not require a generated artifact: %v", err)
	}
}

func TestProvisionSharedPackageSerializesCommandsAcrossConsumers(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	countFile := filepath.Join(t.TempDir(), "invocations")
	dependency := sharedPackageDependency{
		Name: "@vrooli/example",
		Root: root,
		Build: []packagegov.CommandSpec{{
			Name:    "build",
			Run:     []string{"/bin/sh", "-c", `printf x >> "$1"; sleep 0.15; mkdir -p dist; printf built > dist/index.js`, "sh", countFile},
			Outputs: []string{"dist/**"},
		}},
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var output bytes.Buffer
			errs <- provisionSharedPackageWithOptions(dependency, &output, &output, sharedPackageProvisionOptions{
				Home:  home,
				Stdin: strings.NewReader(""),
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("provision shared package: %v", err)
		}
	}

	contents, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatalf("read invocation count: %v", err)
	}
	if got := string(contents); got != "x" {
		t.Fatalf("build invocation marker = %q, want exactly one invocation", got)
	}
}

// TestSharedPackageOutputsFreshDetectsDeletedOutput pins self-healing. A
// generator publishes by mirroring a staging tree, so an interrupted or
// partial publish deletes outputs it should have kept. If unchanged sources
// alone meant "fresh", that gap would never be regenerated.
func TestSharedPackageOutputsFreshDetectsDeletedOutput(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	patterns := []string{"dist/**"}
	writeSharedPackageFixture(t, root, "export const value = 1;\n", "export const value = 1;\n")
	extra := filepath.Join(root, "dist", "extra.js")
	if err := os.WriteFile(extra, []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	digest, err := sharedPackageSourceDigest(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	stampPath, err := sharedPackageStampPath(home, root, "build")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSharedPackageStamp(stampPath, "@vrooli/example", "build", digest, outputsDigestFor(t, root, patterns)); err != nil {
		t.Fatal(err)
	}
	fresh, err := sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if !fresh {
		t.Fatal("complete outputs with unchanged sources must be fresh")
	}

	// Lose one generated file, as a partial publish would.
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	fresh, err = sharedPackageOutputsFresh(home, root, "build", patterns)
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("a deleted output must invalidate freshness so it can be regenerated")
	}
}

func TestSharedPackageConsumedDigestRejectsFutureStampVersion(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	patterns := []string{"dist/**"}
	writeSharedPackageFixture(t, root, "source\n", "output\n")
	command := packagegov.CommandSpec{Name: "build", Outputs: patterns}
	if err := recordSharedPackageStamp(home, sharedPackageDependency{Name: "example", Root: root}, command); err != nil {
		t.Fatal(err)
	}
	path, err := sharedPackageStampPath(home, root, command.Name)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var future map[string]any
	if err := json.Unmarshal(data, &future); err != nil {
		t.Fatal(err)
	}
	future["version"] = sharedPackageStampVersion + 1
	future["output_content_digest"] = "future-incompatible-digest"
	data, err = json.Marshal(future)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	deps := &hostProbeDeps{userHomeDir: func() (string, error) { return home, nil }}
	got, err := sharedPackageConsumedDigest(root, command.Name, patterns, deps)
	if err != nil {
		t.Fatal(err)
	}
	files, err := declaredOutputFiles(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	want, err := sharedPackageOutputsContentDigest(root, sharedPackageConsumedOutputFiles(root, files))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("future stamp trusted: got %q, want recomputed %q", got, want)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, data) {
		t.Fatal("future stamp was overwritten")
	}
}

func TestProtoConsumedDigestIgnoresCompatibilityMarkerButTracksGeneratedBytes(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	artifactRoot := filepath.Join(home, "proto-artifacts")
	t.Setenv(protoArtifactRootEnv, artifactRoot)
	if err := os.MkdirAll(artifactRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	activePath := filepath.Join(artifactRoot, "active.json")
	if err := os.WriteFile(activePath, []byte(`{"artifact_id":"one"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	patterns := []string{"gen/**"}
	generatedPath := filepath.Join(root, "gen", "typescript", "demo", "demo_pb.ts")
	markerPath := filepath.Join(root, "gen", filepath.Base(ProtoArtifactStampPath))
	for _, dir := range []string{filepath.Dir(generatedPath), filepath.Dir(markerPath)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(generatedPath, []byte("export const version = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(markerPath, []byte(`{"artifact_id":"one","source_digest":"source-one"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	command := packagegov.CommandSpec{
		Name:              "generate",
		Run:               []string{"unused"},
		Outputs:           patterns,
		ArtifactSelection: protoArtifactSelection,
	}
	dependency := sharedPackageDependency{Name: "proto", Root: root, Generation: []packagegov.CommandSpec{command}}
	if err := recordSharedPackageStamp(home, dependency, command); err != nil {
		t.Fatalf("record proto output stamp: %v", err)
	}
	stampPath, err := sharedPackageStampPath(home, root, command.Name)
	if err != nil {
		t.Fatal(err)
	}
	_, found, err := readSharedPackageStamp(stampPath)
	if err != nil || !found {
		t.Fatalf("read output stamp: found=%v err=%v", found, err)
	}
	// Model an existing stamp written with the previous all-output digest. The
	// candidate must recognize that digest as old semantics and recompute it.
	allOutputs, err := declaredOutputFiles(root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	legacyDigest, err := sharedPackageOutputsContentDigest(root, allOutputs)
	if err != nil {
		t.Fatal(err)
	}
	legacyStamp, err := os.ReadFile(stampPath)
	if err != nil {
		t.Fatal(err)
	}
	var legacyFields map[string]any
	if err := json.Unmarshal(legacyStamp, &legacyFields); err != nil {
		t.Fatal(err)
	}
	delete(legacyFields, "output_content_digest_version")
	legacyFields["output_content_digest"] = legacyDigest
	legacyStamp, err = json.Marshal(legacyFields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stampPath, legacyStamp, 0o644); err != nil {
		t.Fatal(err)
	}
	fresh, err := sharedPackageOutputsFresh(home, root, command.Name, patterns, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
	if err != nil || !fresh {
		t.Fatalf("recorded Proto output set should be fresh: fresh=%v err=%v", fresh, err)
	}

	deps := &hostProbeDeps{userHomeDir: func() (string, error) { return home, nil }}
	before, err := sharedPackageConsumedDigest(root, command.Name, patterns, deps)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(markerPath, []byte(`{"artifact_id":"two","source_digest":"source-two"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	afterMarkerChange, err := sharedPackageConsumedDigest(root, command.Name, patterns, deps)
	if err != nil {
		t.Fatal(err)
	}
	if before != afterMarkerChange {
		t.Fatalf("compatibility selection marker changed consumer digest: before=%s after=%s", before, afterMarkerChange)
	}
	upgradedStamp, err := os.ReadFile(stampPath)
	if err != nil {
		t.Fatal(err)
	}
	var upgradedFields map[string]any
	if err := json.Unmarshal(upgradedStamp, &upgradedFields); err != nil {
		t.Fatal(err)
	}
	if got := upgradedFields["output_content_digest_version"]; got != float64(sharedPackageOutputContentDigestVersion) {
		t.Fatalf("upgraded output content digest version = %v, want %d", got, sharedPackageOutputContentDigestVersion)
	}

	if err := os.WriteFile(activePath, []byte(`{"artifact_id":"two"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh, err = sharedPackageOutputsFresh(home, root, command.Name, patterns, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("changed active Proto selection must invalidate the generator's freshness stamp")
	}
	afterSelectionChange, err := sharedPackageConsumedDigest(root, command.Name, patterns, deps)
	if err != nil {
		t.Fatal(err)
	}
	if before != afterSelectionChange {
		t.Fatalf("selection-only change changed consumer digest: before=%s after=%s", before, afterSelectionChange)
	}

	if err := os.WriteFile(generatedPath, []byte("export const version = 2;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	afterGeneratedChange, err := sharedPackageConsumedDigest(root, command.Name, patterns, deps)
	if err != nil {
		t.Fatal(err)
	}
	if afterGeneratedChange == before {
		t.Fatal("changed generated TypeScript bytes must invalidate the consumer digest")
	}
	if err := recordSharedPackageStamp(home, dependency, command); err != nil {
		t.Fatalf("record current Proto output set before marker removal: %v", err)
	}
	fresh, err = sharedPackageOutputsFresh(home, root, command.Name, patterns, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
	if err != nil || !fresh {
		t.Fatalf("current Proto output set should be fresh before marker removal: fresh=%v err=%v", fresh, err)
	}

	if err := os.Remove(markerPath); err != nil {
		t.Fatal(err)
	}
	fresh, err = sharedPackageOutputsFresh(home, root, command.Name, patterns, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
	if err != nil {
		t.Fatal(err)
	}
	if fresh {
		t.Fatal("missing compatibility marker must still invalidate the generator output set")
	}
}

func TestSharedPackageConsumedDigestTracksChangedOutputPatterns(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeSharedPackageFixture(t, root, "source\n", "output\n")
	extra := filepath.Join(root, "extra.txt")
	if err := os.WriteFile(extra, []byte("additional output"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := packagegov.CommandSpec{Name: "build", Outputs: []string{"dist/**"}}
	if err := recordSharedPackageStamp(home, sharedPackageDependency{Name: "example", Root: root}, command); err != nil {
		t.Fatal(err)
	}
	deps := &hostProbeDeps{userHomeDir: func() (string, error) { return home, nil }}
	for _, patterns := range [][]string{{"dist/**", "extra.txt"}, {"dist/**"}, {"dist/**", "extra.txt"}} {
		got, err := sharedPackageConsumedDigest(root, command.Name, patterns, deps)
		if err != nil {
			t.Fatal(err)
		}
		files, err := declaredOutputFiles(root, patterns)
		if err != nil {
			t.Fatal(err)
		}
		want, err := sharedPackageOutputsContentDigest(root, sharedPackageConsumedOutputFiles(root, files))
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("patterns %v: got %q, want %q", patterns, got, want)
		}
	}
}
