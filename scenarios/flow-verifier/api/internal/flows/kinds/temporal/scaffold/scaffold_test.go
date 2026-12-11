package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flow-verifier/internal/flows/kinds/temporal/layout"
)

func TestWriteRejectsExistingFlowDir(t *testing.T) {
	root := t.TempDir()
	parent := "ui/src/features/foo"
	flowDir := filepath.Join(root, filepath.FromSlash(parent), "flow")
	if err := os.MkdirAll(flowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Write(Options{
		Root:      root,
		ParentDir: parent,
		FlowID:    "demo.foo.ui",
		Language:  layout.LanguageTypeScript,
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected already-exists rejection, got %v", err)
	}
}

func TestWriteInfersLanguageFromUIPath(t *testing.T) {
	root := t.TempDir()
	parent := "ui/src/features/foo"
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(parent)), 0o755); err != nil {
		t.Fatal(err)
	}
	flowDir, err := Write(Options{
		Root:      root,
		ParentDir: parent,
		FlowID:    "demo.foo.ui",
	})
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if flowDir != parent+"/flow" {
		t.Fatalf("flowDir = %s", flowDir)
	}
	for _, name := range []string{"flow.json", "transition.ts", "fixtures.ts", "flow.test.ts"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(flowDir), name)); err != nil {
			t.Fatalf("expected %s in scaffold: %v", name, err)
		}
	}
}

func TestWriteInfersLanguageFromAPIPath(t *testing.T) {
	root := t.TempDir()
	parent := "api/internal/foo"
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(parent)), 0o755); err != nil {
		t.Fatal(err)
	}
	flowDir, err := Write(Options{
		Root:      root,
		ParentDir: parent,
		FlowID:    "demo.foo.api",
	})
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	for _, name := range []string{"flow.json", "transition.go", "flow_test.go"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(flowDir), name)); err != nil {
			t.Fatalf("expected %s in scaffold: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(flowDir), "fixtures.ts")); err == nil {
		t.Fatalf("Go scaffold should not emit fixtures.ts")
	}
}

func TestWriteUsesRootGoModuleForControlPlaneFlow(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/vrooli\n\ngo 1.23\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := "internal/lifecycle"
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(parent)), 0o755); err != nil {
		t.Fatal(err)
	}
	flowDir, err := Write(Options{
		Root:      root,
		ParentDir: parent,
		FlowID:    "lifecycle.resource-dependency.api",
		Language:  layout.LanguageGo,
	})
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	transition, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(flowDir), "transition.go"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(transition), "example.com/vrooli/internal/lifecycle/flow/generated"; !strings.Contains(got, want) {
		t.Fatalf("transition import does not use root module path %q:\n%s", want, got)
	}
	if strings.Contains(string(transition), "{{SCENARIO_ID}}") {
		t.Fatalf("transition retains scenario placeholder:\n%s", transition)
	}
}

func TestWriteRequiresThreeSegmentFlowID(t *testing.T) {
	root := t.TempDir()
	parent := "ui/src/features/foo"
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(parent)), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Write(Options{
		Root:      root,
		ParentDir: parent,
		FlowID:    "twoseg.only",
	})
	if err == nil || !strings.Contains(err.Error(), "three dotted segments") {
		t.Fatalf("expected three-segment rejection, got %v", err)
	}
}
