package lifecycle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestMultiOutputFreshnessTracksEachInvocation(t *testing.T) {
	root, component := multiOutputFixture(t)
	item := scenario.Scenario{Path: root, Slug: "fixture"}
	item.Manifest.Components = map[string]scenario.Component{"worker": component}
	deps := defaultHostProbeDeps()
	calls := 0
	deps.resolveCompilerInputClosure = func(options buildinfo.GoCompilerInputOptions) (buildinfo.GoCompilerInputClosure, error) {
		calls++
		return buildinfo.ResolveGoCompilerInputClosure(options)
	}
	read := func() map[string]string {
		r, err := (&Runner{Root: root}).freshnessInputsContext(context.Background(), item, deps, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r.Inputs.BuildKeys
	}
	const first = "worker/go_compiler_closure"
	const other = "worker/outputs/worker/validate/go_compiler_closure"
	keys := read()
	if keys[first] == "" || keys[other] == "" || keys[first] == keys[other] || calls != 2 {
		t.Fatalf("missing independent compiler facts, calls %d", calls)
	}
	if warm := read(); calls != 2 || warm[first] != keys[first] || warm[other] != keys[other] {
		t.Fatalf("warm read lost closure evidence or recompiled, calls %d", calls)
	}
	if err := os.WriteFile(filepath.Join(root, "worker", "check", "main.go"), []byte("package main\nfunc main(){println(1)}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if changed := read(); changed[first] != keys[first] || changed[other] == keys[other] {
		t.Fatal("changed secondary source must affect only its own closure")
	}
}

func TestUnsupportedBuilderResolversFailClosed(t *testing.T) {
	for _, spec := range []BuilderSpec{{KeyResolver: "unknown"}, {ClosureResolver: "unavailable"}, {KeyResolver: "go_env"}, {ClosureResolver: "go_list", KeyResolver: "python"}} {
		if _, err := spec.provider(); err == nil {
			t.Fatalf("incomplete provider silently accepted %+v", spec)
		}
	}
}

func TestGoProviderPinsAbsentCompilerConfig(t *testing.T) {
	root, c := multiOutputFixture(t)
	selected := filepath.Join(t.TempDir(), "not-created.env")
	t.Setenv("GOENV", selected)
	item := scenario.Scenario{Path: root, Slug: "fixture"}
	target := componentBuildTarget{Entry: ".", Output: "worker/run"}
	invocation, err := componentGoBuildInvocation(root, item, c, target, target.Output, nil)
	if err != nil {
		t.Fatal(err)
	}
	pinned, dir, err := pinGoBuildInvocationEnvironment(t.Context(), root, invocation)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(selected, []byte("GOFLAGS=-tags=unexpected\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, entry := range pinned.Env {
		if path, ok := strings.CutPrefix(entry, "GOENV="); ok {
			if filepath.Dir(path) != dir {
				t.Fatalf("absent config lost its private authority: %s", path)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("pinned config must stay absent: %v", err)
			}
			return
		}
	}
	t.Fatal("compiler configuration was not pinned")
}

func TestNativeCompilerFlagsPreserveArgumentBoundaries(t *testing.T) {
	snapshot := goBuildInputSnapshot{NativeIncludeDirs: []string{"work space/include"}, NativeLinkDirs: []string{"work space/link"}}
	step, err := snapshot.buildStep(goBuildInvocation{BuildArgv: []string{"go", "build"}, Env: []string{"CGO_CFLAGS='-DNAME=a  b'"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := step.Env["CGO_CFLAGS"]; got != "'-DNAME=a  b' -nostdinc -isystem 'work space/include'" {
		t.Fatalf("unexpected flags %q", got)
	}
	if got := step.Env["CGO_LDFLAGS"]; got != "'-Lwork space/link' '-Bwork space/link"+string(filepath.Separator)+"'" {
		t.Fatalf("unexpected linker flags %q", got)
	}
	if err := appendCompilerFlags(step.Env, "CGO_CFLAGS", `both'"quotes`); err == nil {
		t.Fatal("unrepresentable path accepted")
	}
}
