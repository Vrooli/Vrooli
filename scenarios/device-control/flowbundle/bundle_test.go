package flowbundle

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBundleRoundTripAndBounds(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.bin")
	second := filepath.Join(dir, "second.bin")
	if err := os.WriteFile(first, []byte("image-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("log-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	result := []byte(`{"run_id":"run-1","evidence":[{"id":"a"},{"id":"b"}]}`)
	if err := WriteFiles(&buf, result, []EvidenceFile{{ID: "b", Path: second}, {ID: "a", Path: first}}); err != nil {
		t.Fatal(err)
	}
	bundle, err := Read(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if string(bundle.Result) != string(result) || string(bundle.Evidence["a"]) != "image-bytes" || string(bundle.Evidence["b"]) != "log-bytes" {
		t.Fatalf("bundle = %+v", bundle)
	}
	// Deterministic ordering keeps equal inputs byte-identical.
	var again bytes.Buffer
	if err := WriteFiles(&again, result, []EvidenceFile{{ID: "a", Path: first}, {ID: "b", Path: second}}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), again.Bytes()) {
		t.Fatal("bundle ordering should be deterministic")
	}
}

func TestBundleRejectsInvalidEvidenceAndTruncation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteFiles(&buf, []byte(`{"run_id":"run-1"}`), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(bytes.NewReader(buf.Bytes()[:buf.Len()/2])); err == nil {
		t.Fatal("truncated bundle must be rejected")
	}
	for _, files := range [][]EvidenceFile{
		{{ID: "../escape", Path: file}},
		{{ID: "a", Path: file}, {ID: "a", Path: file}},
	} {
		var invalid bytes.Buffer
		if err := WriteFiles(&invalid, []byte(`{"run_id":"run-1"}`), files); err == nil {
			t.Fatalf("invalid evidence %+v should be rejected", files)
		}
	}
}
