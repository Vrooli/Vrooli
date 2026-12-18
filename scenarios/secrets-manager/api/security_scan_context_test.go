package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPerformSecurityScanAtPropagatesOwnerCancellation(t *testing.T) {
	previousLogger := logger
	logger = NewLogger("security-scan-test")
	t.Cleanup(func() { logger = previousLogger })

	root := t.TempDir()
	scenarios := filepath.Join(root, "scenarios")
	resources := filepath.Join(root, "resources")
	if err := os.MkdirAll(filepath.Join(scenarios, "sample"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(resources, "sample"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenarios, "sample", "main.go"), []byte("package sample\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resources, "sample", "config.yaml"), []byte("name: sample\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := performSecurityScanAt(ctx, vrooliPaths{scenarios: scenarios, resources: resources}, "", "", "")
	if err != context.Canceled {
		t.Fatalf("performSecurityScanAt error = %v, want context.Canceled", err)
	}
	if result != nil {
		t.Fatal("canceled scan returned a partial result")
	}
}
