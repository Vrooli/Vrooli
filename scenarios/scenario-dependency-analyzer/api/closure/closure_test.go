package closure

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestResolverProducesStableClosedInventory(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := NewResolver().Resolve(root, "demo", "sha256:source")
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewResolver().Resolve(root, "demo", "sha256:source")
	if err != nil {
		t.Fatal(err)
	}
	if a.ClosureDigest != b.ClosureDigest || len(a.Files) != 1 {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
}

func TestSelectionClosureCanonicalizesUnionAndRetainsReasons(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "alpha", `{"version":"1.0.0","service":{"name":"alpha"},"dependencies":{"scenarios":{"shared":{"required":true}},"resources":{"database":{"required":true,"versionRange":"^1.0.0"}}}}`)
	writeScenario(t, root, "beta", `{"version":"1.0.0","service":{"name":"beta"},"dependencies":{"scenarios":{"shared":{"required":true}},"resources":{"database":{"required":true,"versionRange":">=1.0.0 <2.0.0"}}}}`)
	writeScenario(t, root, "shared", `{"version":"1.0.0","service":{"name":"shared"}}`)
	writeResource(t, root, "database", `{"name":"database","platforms":{"linux-amd64":"supported"}}`)

	resolver := NewResolver()
	a, err := resolver.ResolveSelection(root, []string{"beta", "alpha"}, Target{OS: "linux", Architecture: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := resolver.ResolveSelection(root, []string{"alpha", "beta"}, Target{OS: "linux", Architecture: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if a.ClosureDigest != b.ClosureDigest || !a.Complete || len(a.Items) != 4 {
		t.Fatalf("canonical union differs: a=%+v b=%+v", a, b)
	}
	var shared Item
	for _, item := range a.Items {
		if item.ID == "scenario:shared" {
			shared = item
		}
	}
	if len(shared.Reasons) != 2 || shared.Reasons[0].Parent != "alpha" || shared.Reasons[1].Parent != "beta" {
		t.Fatalf("shared inclusion reasons = %+v", shared.Reasons)
	}
	var database Item
	for _, item := range a.Items {
		if item.ID == "resource:database" {
			database = item
		}
	}
	if len(database.Constraints) != 2 || len(a.Files) != 7 {
		t.Fatalf("database/files = %+v files=%d", database, len(a.Files))
	}
}

func TestSourceTargetClosureIncludesResourceCodeAndTransitiveResources(t *testing.T) {
	root := t.TempDir()
	writeResource(t, root, "storage", `{"name":"storage","dependencies":["engine"]}`)
	writeResource(t, root, "engine", `{"name":"engine"}`)
	for name, content := range map[string]string{
		"storage/server.go": "package storage\n",
		"engine/engine.go":  "package engine\n",
	} {
		path := filepath.Join(root, "resources", filepath.FromSlash(name))
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	resolver := NewResolver()
	closure, err := resolver.ResolveTargets(root, []SourceTarget{{Kind: "resource", ID: "storage"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool, len(closure.Files))
	for _, file := range closure.Files {
		paths[file.ExportPath] = true
	}
	for _, path := range []string{
		"resources/storage/resource.json",
		"resources/storage/server.go",
		"resources/engine/resource.json",
		"resources/engine/engine.go",
	} {
		if !paths[path] {
			t.Errorf("resource source closure omitted %s", path)
		}
	}
	if closure.Scenario != "" || len(closure.SourceTargets) != 1 || closure.SourceTargets[0] != (SourceTarget{Kind: "resource", ID: "storage"}) {
		t.Fatalf("resource target identity = %+v", closure)
	}
	again, err := resolver.ResolveTargets(root, []SourceTarget{{Kind: "resource", ID: "storage"}})
	if err != nil || again.ClosureDigest != closure.ClosureDigest {
		t.Fatalf("closure is not deterministic: digest=%q again=%q err=%v", closure.ClosureDigest, again.ClosureDigest, err)
	}
}

func TestResourceSourceClosureUsesDeclaredRootModuleGoCLI(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "")
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/mirror\n\ngo 1.24\n")
	writeResource(t, root, "agent", `{"name":"agent","cli":{"enabled":true,"adapter":{"kind":"go_module","module_dir":"cli"},"source_build":{"kind":"go_module"}}}`)
	writeFile(t, root, "resources/agent/cli/main.go", "package main\nimport \"example.com/mirror/packages/shared\"\nfunc main() { _ = shared.Name }\n")
	writeFile(t, root, "resources/agent/cli/internal/helper/helper.go", "package helper\n")
	writeFile(t, root, "packages/shared/shared.go", "package shared\nconst Name = \"fixture\"\n")

	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "resource", ID: "agent"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool, len(closure.Files))
	for _, file := range closure.Files {
		paths[file.ExportPath] = true
	}
	if !closure.Complete || !paths["packages/shared/shared.go"] {
		t.Fatalf("declared root-module CLI closure missed shared compiler input: complete=%t shared=%t unresolved=%v", closure.Complete, paths["packages/shared/shared.go"], closure.Unresolved)
	}
}

func TestScenarioSourceTargetIncludesSharedGoModuleSources(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	root := t.TempDir()
	writeScenario(t, root, "demo", `{"service":{"name":"demo"},"components":{"api":{"build":{"kind":"go_module","dir":"api","entry":"."}},"ui":{"build":{"kind":"node_bundle","dir":"ui"}}}}`)
	writeFile(t, root, "go.mod", "module example.com/vrooli\n\ngo 1.26.0\n")
	writeFile(t, root, "packages/shared/value.go", "package shared\n\nconst Value = 1\n")
	apiMod := "module example.com/demo\n\ngo 1.26.0\n\nrequire example.com/vrooli v0.0.0\n\nreplace example.com/vrooli => ../../..\n"
	writeFile(t, root, "scenarios/demo/api/go.mod", apiMod)
	writeFile(t, root, "scenarios/demo/api/main.go", "package main\n\nimport \"example.com/vrooli/packages/shared\"\n\nfunc main() { _ = shared.Value }\n")
	writeFile(t, root, "scenarios/demo/ui/package.json", `{"dependencies":{"widgets":"file:../../../packages/widgets"}}`)
	writeFile(t, root, "packages/widgets/package.json", `{"name":"widgets"}`)
	writeFile(t, root, "packages/widgets/index.js", "export const value = 1;\n")

	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "scenario", ID: "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool, len(closure.Files))
	for _, file := range closure.Files {
		paths[file.ExportPath] = true
	}
	for _, want := range []string{"go.mod", "packages/shared/value.go", "packages/widgets/index.js", "scenarios/demo/api/main.go"} {
		if !paths[want] {
			t.Errorf("source closure omitted %s", want)
		}
	}
	gotAPIMod, err := os.ReadFile(filepath.Join(root, "scenarios/demo/api/go.mod"))
	if err != nil || string(gotAPIMod) != apiMod {
		t.Fatalf("closure analysis changed the source go.mod: %q, %v", gotAPIMod, err)
	}
	if _, err := os.Stat(filepath.Join(root, "scenarios/demo/api/go.sum")); !os.IsNotExist(err) {
		t.Fatalf("closure analysis wrote go.sum: %v", err)
	}
}

func TestScenarioSourceTargetExcludesNestedInstallAndRuntimeTrees(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".gitignore", "node_modules/\n")
	writeScenario(t, root, "demo", `{"service":{"name":"demo"},"components":{"ui":{"build":{"kind":"node_bundle","dir":"ui"}}}}`)
	writeFile(t, root, "scenarios/demo/ui/package.json", `{}`)
	writeFile(t, root, "scenarios/demo/ui/src/main.ts", "export const answer = 42;\n")
	writeFile(t, root, "scenarios/demo/data/runtime.db", "runtime state")
	writeFile(t, root, "scenarios/demo/api/.runtime-artifacts/snapshots/runtime/generated.go", "package generated\n")
	writeFile(t, root, "scenarios/demo/api/.proto-artifacts-tmp/snapshots/candidate/gen/typescript/package.json", `{}`)
	writeFile(t, root, "scenarios/demo/api/.tmp-artifacts/generated.go", "package generated\n")
	writeFile(t, root, "scenarios/demo/api/.proto-compatibility-candidate/staging.go", "package generated\n")
	nestedStore := filepath.Join(root, "scenarios/demo/ui/node_modules/.pnpm/fake@1/node_modules")
	if err := os.MkdirAll(nestedStore, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing-package", filepath.Join(nestedStore, "@emnapi")); err != nil {
		t.Skipf("symlink fixture is unavailable: %v", err)
	}

	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "scenario", ID: "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool, len(closure.Files))
	for _, file := range closure.Files {
		paths[file.ExportPath] = true
		if strings.Contains(file.ExportPath, "/node_modules/") {
			t.Fatalf("installed package material entered the source closure: %s", file.ExportPath)
		}
		for _, generatedDir := range []string{"/.runtime-artifacts/", "/.proto-artifacts-", "/.tmp-artifacts/", "/.proto-compatibility-"} {
			if strings.Contains(file.ExportPath, generatedDir) {
				t.Fatalf("generated artifact tree entered the source closure: %s", file.ExportPath)
			}
		}
	}
	if !closure.Complete || !paths["scenarios/demo/ui/src/main.ts"] {
		t.Fatalf("valid source was not retained in a complete closure: complete=%t files=%v unresolved=%v", closure.Complete, paths, closure.Unresolved)
	}
	if paths["scenarios/demo/data/runtime.db"] {
		t.Fatal("runtime database entered the source closure")
	}
}

func TestSourceTargetIgnoresGeneratedTreesDuringBuildSurfaceDiscovery(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "scenarios/demo/.vrooli/service.json", `{"service":{"name":"demo"}}`)
	writeFile(t, root, "scenarios/demo/.proto-artifacts-tmp/snapshots/candidate/go.mod", "module generated.scenario\n")
	writeFile(t, root, "scenarios/demo/.runtime-artifacts/snapshots/candidate/generated.go", "package generated\n")
	writeResource(t, root, "helper", `{"name":"helper"}`)
	writeFile(t, root, "resources/helper/.tmp-artifacts/snapshot/go.mod", "module generated.resource\n")
	writeFile(t, root, "resources/helper/.tmp-artifacts/snapshot/generated.go", "package generated\n")

	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{
		{Kind: "scenario", ID: "demo"},
		{Kind: "resource", ID: "helper"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !closure.Complete || len(closure.Unresolved) != 0 {
		t.Fatalf("generated artifacts created build obligations: complete=%t unresolved=%v", closure.Complete, closure.Unresolved)
	}
	for _, file := range closure.Files {
		if strings.Contains(file.ExportPath, ".proto-artifacts-") || strings.Contains(file.ExportPath, ".runtime-artifacts/") || strings.Contains(file.ExportPath, ".tmp-artifacts/") {
			t.Fatalf("generated artifact entered source closure: %s", file.ExportPath)
		}
	}
}

func TestScenarioSourceTargetRejectsDanglingSymlinkWithTreeContext(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "demo", `{"service":{"name":"demo"}}`)
	link := filepath.Join(root, "scenarios", "demo", "api", "testdata", "fixture")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../missing-fixtures/fixture", link); err != nil {
		t.Skipf("symlink fixture is unavailable: %v", err)
	}
	_, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "scenario", ID: "demo"}})
	if err == nil || !strings.Contains(err.Error(), "scenario demo source tree:") || !strings.Contains(err.Error(), "fixture") {
		t.Fatalf("dangling symlink error = %v", err)
	}
}

func TestScenarioSourceTargetUsesExpandedManifestGoFlags(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	occupiedPort := listener.Addr().(*net.TCPAddr).Port
	root := t.TempDir()
	manifest := fmt.Sprintf(`{"service":{"name":"demo"},"ports":{"api":{"env_var":"API_PORT","port":%d}},"environment":{"GOFLAGS":"-tags=demo"},"components":{"api":{"build":{"kind":"go_module","dir":"api","entry":"."}}}}`, occupiedPort)
	writeScenario(t, root, "demo", manifest)
	writeFile(t, root, "go.mod", "module example.com/vrooli\n\ngo 1.26.0\n")
	writeFile(t, root, "scenarios/demo/api/go.mod", "module example.com/demo\n\ngo 1.26.0\n\nrequire example.com/vrooli v0.0.0\n\nreplace example.com/vrooli => ../../..\n")
	writeFile(t, root, "scenarios/demo/api/main_demo.go", "//go:build demo\n\npackage main\n\nimport \"example.com/vrooli/packages/shared\"\n\nfunc main() { _ = shared.Value }\n")
	writeFile(t, root, "scenarios/demo/api/main_default.go", "//go:build !demo\n\npackage main\n\nfunc main() {}\n")
	writeFile(t, root, "packages/shared/value.go", "package shared\n\nconst Value = 1\n")

	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "scenario", ID: "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool, len(closure.Files))
	for _, file := range closure.Files {
		paths[file.ExportPath] = true
	}
	if !closure.Complete || !paths["packages/shared/value.go"] {
		t.Fatalf("manifest GOFLAGS package selection was not captured: complete=%t shared=%t unresolved=%v", closure.Complete, paths["packages/shared/value.go"], closure.Unresolved)
	}
	manifestWithoutTag := fmt.Sprintf(`{"service":{"name":"demo"},"ports":{"api":{"env_var":"API_PORT","port":%d}},"components":{"api":{"build":{"kind":"go_module","dir":"api","entry":"."}}}}`, occupiedPort)
	writeScenario(t, root, "demo", manifestWithoutTag)
	withoutTag, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "scenario", ID: "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range withoutTag.Files {
		if file.ExportPath == "packages/shared/value.go" {
			t.Fatal("shared package remained in source closure after removing manifest GOFLAGS tag")
		}
	}
	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()
	claims, err := store.ListPortClaims(context.Background(), scenarioruntime.PortClaimFilter{})
	if err != nil {
		t.Fatalf("list runtime port claims after source analysis: %v", err)
	}
	if len(claims) != 0 {
		t.Fatalf("read-only source analysis created runtime port claims: %+v", claims)
	}
}

func TestScenarioSourceTargetMarksBrokenSharedModuleClosureIncomplete(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	root := t.TempDir()
	writeScenario(t, root, "demo", `{"service":{"name":"demo"},"components":{"api":{"build":{"kind":"go_module","dir":"api","entry":"."}}}}`)
	writeFile(t, root, "go.mod", "module example.com/vrooli\n\ngo 1.26.0\n")
	writeFile(t, root, "scenarios/demo/api/go.mod", "module example.com/demo\n\ngo 1.26.0\n\nrequire example.com/vrooli v0.0.0\n\nreplace example.com/vrooli => ../../..\n")
	writeFile(t, root, "scenarios/demo/api/main.go", "package main\n\nimport \"example.com/vrooli/packages/missing\"\n\nfunc main() { missing.Use() }\n")

	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "scenario", ID: "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	if closure.Complete || len(closure.Unresolved) == 0 {
		t.Fatalf("broken local module was marked complete: %+v", closure)
	}
}

func TestResourceSourceTargetIncludesSharedGoModuleSources(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	root := t.TempDir()
	writeResource(t, root, "storage", `{"name":"storage"}`)
	writeFile(t, root, "go.mod", "module example.com/vrooli\n\ngo 1.26.0\n")
	writeFile(t, root, "packages/shared/value.go", "package shared\n\nconst Value = 1\n")
	writeFile(t, root, "resources/storage/server/go.mod", "module example.com/storage\n\ngo 1.26.0\n\nrequire example.com/vrooli v0.0.0\n\nreplace example.com/vrooli => ../../../\n")
	writeFile(t, root, "resources/storage/server/main.go", "package main\n\nimport \"example.com/vrooli/packages/shared\"\n\nfunc main() { _ = shared.Value }\n")

	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "resource", ID: "storage"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool, len(closure.Files))
	for _, file := range closure.Files {
		paths[file.ExportPath] = true
	}
	for _, want := range []string{"go.mod", "packages/shared/value.go", "resources/storage/server/main.go"} {
		if !paths[want] {
			t.Errorf("source closure omitted %s; unresolved=%v", want, closure.Unresolved)
		}
	}
}

func writeFile(t *testing.T, root, relative, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScenarioSourceClosureIncludesResourceImplementation(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "app", `{"service":{"name":"app"},"dependencies":{"resources":{"store":{"required":true}}}}`)
	writeResource(t, root, "store", `{"name":"store"}`)
	resourceCode := filepath.Join(root, "resources", "store", "store.go")
	if err := os.WriteFile(resourceCode, []byte("package store\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	closure, err := NewResolver().ResolveSelection(root, []string{"app"}, Target{OS: "linux", Architecture: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range closure.Files {
		if file.ExportPath == "resources/store/store.go" {
			return
		}
	}
	t.Fatalf("scenario closure omitted required resource implementation: %+v", closure.Files)
}

func TestResolveTargetsRejectsUnknownKindsAndUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	for _, target := range []SourceTarget{{Kind: "package", ID: "api-core"}, {Kind: "resource", ID: "../outside"}, {Kind: "scenario", ID: ""}} {
		if _, err := NewResolver().ResolveTargets(root, []SourceTarget{target}); err == nil {
			t.Errorf("ResolveTargets(%+v) unexpectedly succeeded", target)
		}
	}
}

func TestSelectionClosureFailsBeforeShipmentForMissingDeclarationAndCycle(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "app", `{"service":{"name":"app"},"dependencies":{"scenarios":{"missing":{"required":true}}}}`)
	_, err := NewResolver().ResolveSelection(root, []string{"app"}, Target{OS: "linux", Architecture: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "missing required scenario declaration") || !strings.Contains(err.Error(), "app -> missing") {
		t.Fatalf("missing declaration error = %v", err)
	}

	writeScenario(t, root, "first", `{"service":{"name":"first"},"dependencies":{"scenarios":{"second":{"required":true}}}}`)
	writeScenario(t, root, "second", `{"service":{"name":"second"},"dependencies":{"scenarios":{"first":{"required":true}}}}`)
	_, err = NewResolver().ResolveSelection(root, []string{"first"}, Target{OS: "linux", Architecture: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "first -> second -> first") {
		t.Fatalf("cycle error = %v", err)
	}
}

func TestSourceTargetClosureIncludesFiniteFilesAcrossScenarioCycle(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "first", `{"service":{"name":"first"},"dependencies":{"scenarios":{"second":{"required":true}}},"hostSafeguards":[{"name":"workspace_sandbox_userns","required":true}]}`)
	writeScenario(t, root, "second", `{"service":{"name":"second"},"dependencies":{"scenarios":{"first":{"required":true}}}}`)
	if err := os.MkdirAll(filepath.Join(root, "internal", "safeguards", "workspace-sandbox-userns"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "safeguards", "workspace-sandbox-userns", "safeguard.json"), []byte(`{"name":"workspace_sandbox_userns"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"first": "first source\n", "second": "second source\n"} {
		path := filepath.Join(root, "scenarios", name, "README.txt")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	closure, err := NewResolver().ResolveTargets(root, []SourceTarget{{Kind: "scenario", ID: "first"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]bool, len(closure.Files))
	for _, file := range closure.Files {
		paths[file.ExportPath] = true
	}
	for _, path := range []string{"scenarios/first/README.txt", "scenarios/second/README.txt", "internal/safeguards/workspace-sandbox-userns/safeguard.json"} {
		if !paths[path] {
			t.Errorf("source closure is missing %q (items: %+v; files: %+v)", path, closure.Items, closure.Files)
		}
	}
}

func TestSelectionClosureRejectsVersionPlatformAndSafeguardGaps(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "one", `{"service":{"name":"one"},"dependencies":{"resources":{"engine":{"required":true,"versionRange":"^1.0.0"}}}}`)
	writeScenario(t, root, "two", `{"service":{"name":"two"},"dependencies":{"resources":{"engine":{"required":true,"versionRange":">=2.0.0"}}}}`)
	writeResource(t, root, "engine", `{"name":"engine","platforms":{"linux-amd64":"supported"}}`)
	_, err := NewResolver().ResolveSelection(root, []string{"one", "two"}, Target{OS: "linux", Architecture: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "incompatible version constraints") {
		t.Fatalf("version error = %v", err)
	}

	writeScenario(t, root, "mac-only", `{"service":{"name":"mac-only"},"dependencies":{"resources":{"engine":{"required":true}}}}`)
	writeResource(t, root, "engine-mac", `{"name":"engine-mac","platforms":{"macos":"supported"}}`)
	writeScenario(t, root, "mac-capability", `{"service":{"name":"mac-capability"},"dependencies":{"resources":{"engine-mac":{"required":true}}}}`)
	_, err = NewResolver().ResolveSelection(root, []string{"mac-capability"}, Target{OS: "linux", Architecture: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "incompatible with linux/amd64") {
		t.Fatalf("platform error = %v", err)
	}

	writeScenario(t, root, "partial-capability", `{"service":{"name":"partial-capability"},"dependencies":{"resources":{"partial-engine":{"required":true}}}}`)
	writeResource(t, root, "partial-engine", `{"name":"partial-engine","platforms":{"linux-amd64":"partial"}}`)
	_, err = NewResolver().ResolveSelection(root, []string{"partial-capability"}, Target{OS: "linux", Architecture: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "incompatible with linux/amd64") {
		t.Fatalf("partial platform error = %v", err)
	}

	writeScenario(t, root, "guarded", `{"service":{"name":"guarded"},"hostSafeguards":[{"name":"missing-guard","required":true}]}`)
	_, err = NewResolver().ResolveSelection(root, []string{"guarded"}, Target{OS: "linux", Architecture: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "missing required host_safeguard declaration") {
		t.Fatalf("safeguard error = %v", err)
	}
}

func TestSelectionClosureCarriesOpaqueCredentialReferenceOnly(t *testing.T) {
	root := t.TempDir()
	writeScenario(t, root, "credentialed", `{"service":{"name":"credentialed"},"credentials":{"descriptors":[{"logical_id":"provider/api","field":"token","required":true}]}}`)
	if err := os.WriteFile(filepath.Join(root, "scenarios", "credentialed", ".env"), []byte("provider/api=secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := NewResolver().ResolveSelection(root, []string{"credentialed"}, Target{OS: "linux", Architecture: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 2 || result.Items[0].Kind != "credential_ref" && result.Items[1].Kind != "credential_ref" {
		t.Fatalf("credential item = %+v", result.Items)
	}
	for _, item := range result.Items {
		if strings.Contains(item.ID, "secret") || strings.Contains(item.Name, "secret") {
			t.Fatalf("secret leaked into closure: %+v", item)
		}
	}
}

func writeScenario(t *testing.T, root, name, manifest string) {
	t.Helper()
	path := filepath.Join(root, "scenarios", name, ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(path)), "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeResource(t *testing.T, root, name, manifest string) {
	t.Helper()
	path := filepath.Join(root, "resources", name, "resource.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}
