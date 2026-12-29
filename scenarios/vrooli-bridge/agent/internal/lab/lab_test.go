package lab

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApprovedRequiresExactRegularMarker(t *testing.T) {
	dir := t.TempDir()
	if Approved(dir) {
		t.Fatal("accepted a missing marker")
	}
	path := filepath.Join(dir, "disposable-lab.json")
	valid := `{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":true}`
	if err := os.WriteFile(path, []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	if !Approved(dir) {
		t.Fatal("refused the exact marker")
	}
	if Approved("") || Approved(filepath.Join(dir, "missing")) {
		t.Fatal("accepted an empty or wrong state dir")
	}
	for name, content := range map[string]string{
		"unknown":    `{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":true,"extra":1}`,
		"false":      `{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":false}`,
		"schema":     `{"schema_version":"other","approved":true}`,
		"trailing":   valid + `{}`,
		"oversized":  valid + string(make([]byte, maxMarkerBytes)),
		"duplicate":  `{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":false,"approved":true}`,
		"not-json":   `approved`,
		"wrong-case": `{"schema_version":"vrooli-bridge-disposable-lab/v1","Approved":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if Approved(dir) {
				t.Fatal("accepted a mutated marker")
			}
		})
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "target"), path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if Approved(dir) {
		t.Fatal("accepted a linked marker")
	}
}
