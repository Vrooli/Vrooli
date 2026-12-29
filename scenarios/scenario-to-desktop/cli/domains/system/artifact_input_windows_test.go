package system

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsCandidateHeldDuringValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Résumé 杏.exe")
	renamed := filepath.Join(dir, "changed")
	if err := os.WriteFile(path, []byte("inert"), 0600); err != nil {
		t.Fatal(err)
	}
	file, _, err := openValidationArtifact(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := os.WriteFile(path, []byte("other"), 0600); err == nil {
		t.Fatal("writer opened verified candidate during validation")
	}
	if err := os.Rename(path, renamed); err == nil {
		t.Fatal("candidate moved during validation")
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, renamed); err != nil {
		t.Fatalf("validation left a lock: %v", err)
	}
}
