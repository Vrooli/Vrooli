package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/proto/protogen"
)

func TestResolveProtoRootFromRepositoryRoot(t *testing.T) {
	root := t.TempDir()
	proto := filepath.Join(root, "packages", "proto")
	writeProtoMarkers(t, proto)

	got, err := resolveProtoRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != proto {
		t.Fatalf("resolveProtoRoot = %q, want %q", got, proto)
	}
}

func TestResolveProtoRootFromNestedPackagesDirectory(t *testing.T) {
	root := t.TempDir()
	proto := filepath.Join(root, "packages", "proto")
	writeProtoMarkers(t, proto)

	got, err := resolveProtoRoot(filepath.Join(root, "packages", "proto", "cmd", "protogen"))
	if err != nil {
		t.Fatal(err)
	}
	if got != proto {
		t.Fatalf("resolveProtoRoot = %q, want %q", got, proto)
	}
}

func TestCleanStagingRemovesOrphansWithoutDeletingGen(t *testing.T) {
	root := t.TempDir()
	proto := filepath.Join(root, "packages", "proto")
	writeProtoMarkers(t, proto)
	genFile := filepath.Join(proto, "gen", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(genFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(genFile, []byte("committed compatibility output"), 0o644); err != nil {
		t.Fatal(err)
	}

	runtimeRoot := filepath.Join(root, "runtime", "proto")
	orphans := []string{
		filepath.Join(root, "packages", ".proto-gen-stage-orphan"),
		filepath.Join(proto, ".proto-compatibility-orphan"),
		filepath.Join(runtimeRoot, "staging", ".proto-descriptor-orphan"),
	}
	old := time.Now().Add(-24 * time.Hour)
	for _, orphan := range orphans {
		if err := os.MkdirAll(orphan, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(orphan, old, old); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	t.Setenv(protogen.ArtifactRootEnv, runtimeRoot)
	if err := run(context.Background(), []string{"clean-staging"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, orphan := range orphans {
		if _, err := os.Stat(orphan); !os.IsNotExist(err) {
			t.Errorf("orphan staging tree still exists at %s (stat err %v)", orphan, err)
		}
	}
	if data, err := os.ReadFile(genFile); err != nil || string(data) != "committed compatibility output" {
		t.Fatalf("gen output changed: data=%q err=%v", data, err)
	}
}

func writeProtoMarkers(t *testing.T, proto string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(proto, "schemas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proto, "buf.yaml"), []byte("version: v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}
