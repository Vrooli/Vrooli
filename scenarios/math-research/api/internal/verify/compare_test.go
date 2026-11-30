package verify

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExportModuleMounts(t *testing.T) {
	w := worker{root: t.TempDir()}
	dir := filepath.Join(w.root, "candidate")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Candidate.olean", "Candidate.olean.private", "Unrelated.olean"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	mounts, err := w.exportModuleMounts("candidate", "Candidate")
	want := []mount{
		{host: "candidate/Candidate.olean", guest: "/module/Candidate.olean"},
		{host: "candidate/Candidate.olean.private", guest: "/module/Candidate.olean.private"},
	}
	if err != nil || !reflect.DeepEqual(mounts, want) {
		t.Fatalf("module mounts = %+v, %v; want %+v", mounts, err, want)
	}
	if err := os.Symlink("Unrelated.olean", filepath.Join(dir, "Candidate.olean.server")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.exportModuleMounts("candidate", "Candidate"); err == nil {
		t.Fatal("expected a symlink at an optional sidecar path to be rejected")
	}
}
