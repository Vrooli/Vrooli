package stateformattest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStringConstantsReadsEveryNameInAGroupedSpec(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "constants.go"), []byte(`package sample

const (
	A, B = "a", "b"
	C    = "c"
)
`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := stringConstants(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "a", "B": "b", "C": "c"}
	if len(got) != len(want) {
		t.Fatalf("constants = %v, want %v; a grouped spec must not hide every name but the first", got, want)
	}
	for name, value := range want {
		if got[name] != value {
			t.Fatalf("%s = %q, want %q", name, got[name], value)
		}
	}
}

func TestStringConstantsSkipsSpecsItCannotAttributePerName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "constants.go"), []byte(`package sample

const (
	A, B = shared()
)
`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := stringConstants(dir)
	if err != nil {
		t.Fatal(err)
	}
	// A shared expression is not a plain per-name string list; guessing would
	// classify the wrong name.
	if len(got) != 0 {
		t.Fatalf("constants = %v, want none", got)
	}
}
