package lifecycle

import (
	"path/filepath"
	"strings"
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

// A governed output can be a package below its owner root. pnpm installs
// paths relative to gen/typescript and can lack an entire newly added folder.
// Even a matching sidecar must not certify the old snapshot.
func TestGeneratedInstallChecksTheConsumedProjection(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "scenarios", "alpha")
	ui := filepath.Join(app, "ui")
	owner := filepath.Join(root, "packages", "proto")
	source := filepath.Join(owner, "gen", "typescript")
	installed := filepath.Join(ui, "node_modules", "@vrooli", "proto-types")
	packagegovtest.WritePackageManifest(t, root, "proto", packagegovtest.PackageManifest(
		"proto", packagegovtest.WithPackageModuleIdentifiers("@vrooli/proto-types"),
		packagegovtest.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{
			Name: "types", Identifiers: []string{"@vrooli/proto-types"}, Consumers: []packagegov.ConsumerClass{packagegov.ConsumerScenarioUI},
		}),
		packagegovtest.WithPackageGenerateCommands(packagegov.CommandSpec{Name: "generate", Run: []string{"go", "generate"}, Outputs: []string{"gen/**"}}),
	))
	writeFreshnessBuildInputFile(t, filepath.Join(ui, "package.json"), `{"dependencies":{"@vrooli/proto-types":"file:../../../packages/proto/gen/typescript"}}`)
	writeFreshnessBuildInputFile(t, filepath.Join(ui, "src", "App.tsx"), `import { list } from "@vrooli/proto-types/app/v1/app_pb";`)
	writeFreshnessBuildInputFile(t, filepath.Join(ui, "node_modules", ".modules.yaml"), "linked")
	writeFreshnessBuildInputFile(t, filepath.Join(owner, "gen", "go", "elsewhere.go"), "package elsewhere")
	writeFreshnessBuildInputFile(t, filepath.Join(source, "unused", "v1", "extra_pb.ts"), "export const x=1;")
	for _, dir := range []string{source, installed} {
		writeFreshnessBuildInputFile(t, filepath.Join(dir, "package.json"), `{"name":"@vrooli/proto-types","exports":{"./*":{"types":"./*.ts","import":"./*.ts"}}}`)
		writeFreshnessBuildInputFile(t, filepath.Join(dir, "app", "v1", "app_pb.ts"), `export { list } from "../../shared/v1/added/item_pb";`)
	}
	path := "shared/v1/added/item_pb.ts"
	writeFreshnessBuildInputFile(t, filepath.Join(source, path), "export const list = 1;")
	component := scenario.Component{Role: "ui", Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"}}
	spec := builderRegistry["pnpm_vite"]
	deps := defaultHostProbeDeps()
	for _, choice := range []string{"missing folder", "same length change", "matching"} {
		t.Run(choice, func(t *testing.T) {
			switch choice {
			case "same length change":
				writeFreshnessBuildInputFile(t, filepath.Join(installed, path), "export const list = 0;")
			case "matching":
				writeFreshnessBuildInputFile(t, filepath.Join(installed, path), "export const list = 1;")
			}
			digest, err := installInputsDigest(root, app, component, spec, &deps)
			if err != nil {
				t.Fatal(err)
			}
			writeFreshnessBuildInputFile(t, installDigestPath(app, component, spec), `{"digest":"`+digest+`"}`)
			needs, why, err := installNeeded(root, app, component, spec, &deps)
			if err != nil {
				t.Fatal(err)
			}
			recordErr := recordInstallDigest(root, app, component, spec, &deps)
			if choice == "matching" {
				if needs || recordErr != nil {
					t.Fatalf("complete consumer needs reinstall: %s, record: %v", why, recordErr)
				}
				return
			}
			if !needs || !strings.Contains(why, path) {
				t.Errorf("stale generated file was not identified: install=%t reason=%q", needs, why)
			}
			if recordErr == nil || !strings.Contains(recordErr.Error(), path) {
				t.Errorf("install receipt accepted stale generated file: %v", recordErr)
			}
		})
	}
}
