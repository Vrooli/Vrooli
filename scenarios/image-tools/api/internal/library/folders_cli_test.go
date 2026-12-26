//go:build image_tools_transfer

package library

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"image-tools/internal/jobs"
	"image-tools/internal/steps"
)

// Drive the real CLI against a private API, a disk-backed SQLite catalog and
// temporary originals. Refuse one upload before it reaches the server.
func TestFolderCLIResumeAndRelink(t *testing.T) {
	f, run, uploads := folderCLI(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	raw := solid(t, 2)
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(a, solid(t, 1))
	write(b, raw)
	info, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	run(false, "folder-import", dir)
	interrupted := checkFolderRun(t, f, "failed", 1)
	// Preserve the name, size and timestamp while replacing the contents.
	for _, changed := range []bool{true, false} {
		replacement := append([]byte(nil), raw...)
		if changed {
			replacement[25] ^= 1
		}
		write(b, replacement)
		if err = os.Chtimes(b, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		run(!changed, "folder-import", dir, "--resume-run", interrupted.ID)
		if changed {
			checkFolderRun(t, f, "failed", 1)
		}
	}
	checkFolderRun(t, f, "completed", 2)
	if uploads.Load() != 3 {
		t.Fatalf("expected only the failed photo to retry, got %d uploads", uploads.Load())
	}
	confirmFolderMove(t, f, dir, run)
}

func checkFolderRun(t *testing.T, f *galleryFixture, status string, imported int) ImportRun {
	t.Helper()
	runs, err := f.repo.ListImportRuns(f.ctx, f.owner, f.library)
	if err != nil || len(runs) != 1 || runs[0].Status != status || runs[0].Imported != imported {
		t.Fatalf("got %+v %v", runs, err)
	}
	return runs[0]
}

func confirmFolderMove(t *testing.T, f *galleryFixture, dir string, run func(bool, string, ...string)) {
	t.Helper()
	if err := os.Rename(filepath.Join(dir, "b.png"), filepath.Join(dir, "new.png")); err != nil {
		t.Fatal(err)
	}
	run(true, "folder-reconcile", dir)
	runs, _, err := f.repo.ListFolderReconciliations(f.ctx, f.owner, f.library, f.folder, 1, "")
	if err != nil || len(runs) != 1 || runs[0].MoveCandidateCount != 1 {
		t.Fatal(runs, err)
	}
	items, _, err := f.repo.ListFolderReconciliationItems(f.ctx, f.owner, f.library, f.folder, runs[0].ID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	run(true, "folder-relink", dir, moveSource(t, items), "new.png")
	run(true, "folder-reconcile", dir)
	latest, _, err := f.repo.ListFolderReconciliations(f.ctx, f.owner, f.library, f.folder, 1, "")
	if err != nil || len(latest) != 1 || latest[0].UnchangedCount != 2 {
		t.Fatal(latest, err)
	}
	f.list("", 2)
}

func moveSource(t *testing.T, items []FolderReconciliationItem) string {
	t.Helper()
	for _, item := range items {
		if item.OutcomeState == "move_candidate" && item.Observed {
			return item.RelatedPath
		}
	}
	t.Fatal("missing destination")
	return ""
}

func folderCLI(t *testing.T) (*galleryFixture, func(bool, string, ...string), *atomic.Int32) {
	t.Helper()
	home := t.TempDir()
	cli := filepath.Join(home, "image-tools")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, ".")
	build.Dir = "../../../cli"
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v %s", err, out)
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA foreign_keys=ON;" + jobs.Schema() + steps.Schema() + Schema()); err != nil {
		t.Fatal(err)
	}
	f := galleryAt(t, NewSQLRepository(db), db, t.TempDir())
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/import") && uploads.Add(1) == 2 {
			http.Error(w, "interrupted", 503)
			return
		}
		f.h.ServeHTTP(w, r.WithContext(f.ctx))
	}))
	t.Cleanup(server.Close)
	run := func(ok bool, name string, args ...string) {
		t.Helper()
		argv := append([]string{"--api-base", server.URL, "library", name, f.library, f.folder}, args...)
		cmd := exec.CommandContext(t.Context(), cli, argv...)
		cmd.Env = []string{"HOME=" + home, "VROOLI_HOME=" + home, "IMAGE_TOOLS_API_BASE=" + server.URL, "NO_PROXY=127.0.0.1"}
		if out, err := cmd.CombinedOutput(); (err == nil) != ok {
			t.Fatalf("%s expected success=%t: %v %s", name, ok, err, out)
		}
	}
	return f, run, &uploads
}
