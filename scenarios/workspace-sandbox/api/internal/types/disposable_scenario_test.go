package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestDeriveDisposableScenarioInstanceSeparatesSandboxIdentityRoots(t *testing.T) {
	project := t.TempDir()
	scope := project
	stateBase := t.TempDir()
	mergedA, mergedB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, merged := range []string{mergedA, mergedB} {
		if err := os.MkdirAll(filepath.Join(merged, "scenarios", "alpha", ".vrooli"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(merged, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a, err := DeriveDisposableScenarioInstance(&Sandbox{ID: uuid.New(), Status: StatusActive, ScopePath: scope, ProjectRoot: project, MergedDir: mergedA}, "alpha", stateBase)
	if err != nil {
		t.Fatalf("derive A: %v", err)
	}
	b, err := DeriveDisposableScenarioInstance(&Sandbox{ID: uuid.New(), Status: StatusActive, ScopePath: scope, ProjectRoot: project, MergedDir: mergedB}, "alpha", stateBase)
	if err != nil {
		t.Fatalf("derive B: %v", err)
	}
	if a.Variant == b.Variant || a.LockKey == b.LockKey || a.PortNamespace == b.PortNamespace || a.StateRoot == b.StateRoot || a.SourceRoot == b.SourceRoot || a.BuildOutputRoot == b.BuildOutputRoot {
		t.Fatalf("sandbox identities overlap: A=%+v B=%+v", a, b)
	}
	if a.StateRoot == filepath.Join(a.SourceRoot, "state") {
		t.Fatal("state root is inside mutable merged source")
	}
	if rel, err := filepath.Rel(a.StateRoot, a.BuildOutputRoot); err != nil || rel != "build-output" {
		t.Fatalf("build output root must be isolated under instance state: root=%q output=%q rel=%q err=%v", a.StateRoot, a.BuildOutputRoot, rel, err)
	}
	if a.BuildOutputRoot == a.SourceRoot || a.BuildOutputRoot == b.BuildOutputRoot {
		t.Fatalf("build output must be distinct per sandbox and separate from mutable source: A=%+v B=%+v", a, b)
	}
}

func TestDisposableScenarioChildIdentityIsNotPublicJSON(t *testing.T) {
	instance := DisposableScenarioInstance{
		Child: &DisposableScenarioChild{PID: 91001, ProcessGroup: 91001, StartTicks: 441, BootID: "00000000-0000-0000-0000-000000000001"},
	}
	encoded, err := json.Marshal(instance)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "child") || strings.Contains(string(encoded), "bootId") || strings.Contains(string(encoded), "91001") {
		t.Fatalf("internal child identity leaked in public JSON: %s", encoded)
	}
}

func TestDeriveDisposableScenarioInstanceRequiresActiveScopedSandboxSource(t *testing.T) {
	project := t.TempDir()
	merged := t.TempDir()
	sb := &Sandbox{ID: uuid.New(), Status: StatusStopped, ScopePath: project, ProjectRoot: project, MergedDir: merged}
	if _, err := DeriveDisposableScenarioInstance(sb, "alpha", t.TempDir()); err == nil {
		t.Fatal("stopped sandbox produced a disposable instance")
	}
	sb.Status = StatusActive
	sb.ScopePath = filepath.Join(project, "other")
	if _, err := DeriveDisposableScenarioInstance(sb, "alpha", t.TempDir()); err == nil {
		t.Fatal("scenario outside sandbox scope was accepted")
	}
}
