package validation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNonScenarioGateFailsOnDeclarationError(t *testing.T) {
	root := t.TempDir()
	resourceDir := filepath.Join(root, "resources", "fixture")
	dataDir := filepath.Join(resourceDir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "payload"), []byte("too-large"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resourceDir, "resource.json"), []byte(`{"name":"fixture","storage":{"entries":{"data":{"rung":"owned","path":"data","kind":"dir","regenerable":true,"budget":{"max_bytes":"1B"}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := New(Deps{RepoRoot: root}).validateNonScenarioGate(context.Background(), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if result.OwnerCount != 3 || result.ErrorCount == 0 {
		t.Fatalf("gate result = %+v, want three owners including aggregate subjects and an error", result)
	}
}

func TestNonScenarioGateStopsWhenRequestIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := New(Deps{RepoRoot: t.TempDir()}).validateNonScenarioGate(ctx, "linux")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("gate error = %v, want context canceled", err)
	}
}

func TestNonScenarioGatePassesCurrentShape(t *testing.T) {
	root := t.TempDir()
	resourceDir := filepath.Join(root, "resources", "fixture")
	if err := os.MkdirAll(resourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resourceDir, "resource.json"), []byte(`{"name":"fixture","storage":{"entries":{"data":{"rung":"owned","path":"data","kind":"dir","regenerable":true,"budget":{"max_bytes":"1MiB"}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := New(Deps{RepoRoot: root}).validateNonScenarioGate(context.Background(), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if result.OwnerCount != 3 || result.ErrorCount != 0 {
		t.Fatalf("gate result = %+v, want three owners including aggregate subjects and no errors", result)
	}
}
