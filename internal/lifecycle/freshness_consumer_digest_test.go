package lifecycle

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/packagegov"
	packagegovtest "github.com/vrooli/vrooli/internal/packagegov/packagegovtest"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestGeneratedPackageFreshnessKeyUsesConsumerProjection(t *testing.T) {
	repoRoot := t.TempDir()
	packageRoot := filepath.Join(repoRoot, "packages", "proto")
	consumerRoot := filepath.Join(packageRoot, "gen", "typescript")
	uiRoot := filepath.Join(repoRoot, "scenarios", "alpha", "ui")
	installedRoot := filepath.Join(uiRoot, "node_modules", "@vrooli", "proto-types")

	packagegovtest.WritePackageManifest(t, repoRoot, "proto", packagegovtest.PackageManifest(
		"proto",
		packagegovtest.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{
			Name:        "proto-types",
			Identifiers: []string{"@vrooli/proto-types"},
			Consumers:   []packagegov.ConsumerClass{packagegov.ConsumerScenarioUI},
		}),
	))
	writeFreshnessBuildInputFile(t, filepath.Join(uiRoot, "package.json"), `{"dependencies":{"@vrooli/proto-types":"file:../../../packages/proto/gen/typescript"}}`)
	writeFreshnessBuildInputFile(t, filepath.Join(uiRoot, "src", "App.tsx"), `import { FocusService } from "@vrooli/proto-types/example/v1/focus/focus_pb";
export const App = FocusService;
`)
	writeFreshnessBuildInputFile(t, filepath.Join(consumerRoot, "package.json"), `{"name":"@vrooli/proto-types","exports":{"./*":{"types":"./*.ts","import":"./*.ts"}}}`)
	writeFreshnessBuildInputFile(t, filepath.Join(installedRoot, "package.json"), `{"name":"@vrooli/proto-types","exports":{"./*":{"types":"./*.ts","import":"./*.ts"}}}`)
	for _, root := range []string{consumerRoot, installedRoot} {
		writeFreshnessBuildInputFile(t, filepath.Join(root, "example", "v1", "focus", "focus_pb.ts"), `import type { Cell } from "../shared/model_pb";
export const FocusService = {} as Cell;
`)
		writeFreshnessBuildInputFile(t, filepath.Join(root, "example", "v1", "shared", "model_pb.ts"), `export type Cell = { status: number };
`)
	}
	unrelatedOutput := filepath.Join(consumerRoot, "image-tools", "v1", "models", "models_pb.ts")
	writeFreshnessBuildInputFile(t, unrelatedOutput, `export const Model = "first";
`)

	deps := defaultHostProbeDeps()
	artifacts := func() artifactFreshness {
		t.Helper()
		items, err := componentFreshnessArtifacts(filepath.Dir(uiRoot), repoRoot, scenario.Component{
			Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"},
		}, deps)
		if err != nil {
			t.Fatalf("component freshness artifacts: %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("component freshness artifacts = %d, want one UI artifact", len(items))
		}
		if _, fallback := items[0].KeyInputs["shared_package:@vrooli/proto-types:generate"]; fallback {
			t.Fatalf("generated consumer key fell back to whole-package output digest: %#v", items[0].KeyInputs)
		}
		if _, ok := items[0].KeyInputs["shared_package:@vrooli/proto-types:consumed"]; !ok {
			t.Fatalf("generated consumer digest is missing: %#v", items[0].KeyInputs)
		}
		return items[0]
	}

	initial := artifacts()
	writeFreshnessBuildInputFile(t, unrelatedOutput, `export const Model = "unrelated change";
`)
	if got := artifacts().KeyInputs["shared_package:@vrooli/proto-types:consumed"]; got != initial.KeyInputs["shared_package:@vrooli/proto-types:consumed"] {
		t.Fatalf("unimported generated output changed the UI freshness key: before=%s after=%s", initial.KeyInputs["shared_package:@vrooli/proto-types:consumed"], got)
	}
	writeFreshnessBuildInputFile(t, filepath.Join(uiRoot, "dist", "index.html"), "built UI")
	runner := &Runner{Root: repoRoot}
	if err := runner.stampArtifactFreshness(initial); err != nil {
		t.Fatalf("stamp UI artifact: %v", err)
	}
	verdict, err := runner.evaluateArtifactFreshness(artifacts(), deps)
	if err != nil || verdict.Stale {
		t.Fatalf("unimported generated output should remain fresh: %+v %v", verdict, err)
	}

	for _, root := range []string{consumerRoot, installedRoot} {
		writeFreshnessBuildInputFile(t, filepath.Join(root, "example", "v1", "focus", "focus_pb.ts"), `import type { Cell } from "../shared/model_pb";
export const FocusService = { changed: true } as Cell;
`)
	}
	verdict, err = runner.evaluateArtifactFreshness(artifacts(), deps)
	if err != nil {
		t.Fatalf("evaluate after imported proto change: %v", err)
	}
	if !verdict.Stale {
		t.Fatal("an imported generated output change did not invalidate the UI bundle")
	}
}
