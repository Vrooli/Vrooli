package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicWriteReplacesGraphWithoutPartialOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "graph.json")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(path, []byte("new graph\n")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new graph\n" {
		t.Fatalf("graph = %q", got)
	}
}
