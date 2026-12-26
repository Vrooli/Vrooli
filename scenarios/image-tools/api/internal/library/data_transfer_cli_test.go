//go:build image_tools_transfer

package library

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// A real CLI binary talks to the library's HTTP handler. The command environment
// has no inherited endpoint, profile, credentials or operator storage.
func TestPortableCLIRecovery(t *testing.T) {
	home := t.TempDir()
	cli := filepath.Join(home, "image-tools")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, ".")
	build.Dir = "../../../cli"
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v %s", err, out)
	}

	f := newGalleryFixture(t)
	photo := f.upload("Frame.png", solid(t, 19), 201, map[string]string{"album": "Summer"})
	f.call("POST", "/assets/"+photo.ID+"/tags", `{"label":"Ocean"}`, 201, nil)
	f.call("PUT", "/assets/"+photo.ID+"/review", `{"favorite":true,"rating":4,"review_state":"keep","note":"Source note"}`, 200, nil)
	f.call("PUT", "/assets/"+photo.ID+"/private", `{"private":true}`, 200, nil)
	var snapshot struct{ Run PhotoDataExportRun }
	f.call("POST", "/data-exports", "{}", 201, &snapshot)
	destination, err := f.repo.CreateLibrary(f.ctx, f.owner, "Fresh", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := f.repo.useFolder(f.ctx, f.owner, destination.ID, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	var downloads, uploads, apply atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/original") && downloads.Add(1) == 1:
			http.Error(w, "simulated interruption before original", 503)
			return
		case strings.HasSuffix(r.URL.Path, "/import"):
			uploads.Add(1)
		case strings.HasSuffix(r.URL.Path, "/records") && r.Method == "POST" && apply.Add(1) == 1:
			// The server commits the first batch but the client loses the reply.
			response := httptest.NewRecorder()
			f.h.ServeHTTP(response, r.WithContext(f.ctx))
			if response.Code != 200 {
				t.Errorf("record checkpoint: %d %s", response.Code, response.Body.String())
			}
			http.Error(w, "lost acknowledgement", 503)
			return
		}
		f.h.ServeHTTP(w, r.WithContext(f.ctx))
	}))
	t.Cleanup(server.Close)
	run := func(succeed bool, args ...string) string {
		t.Helper()
		command := exec.CommandContext(t.Context(), cli, append([]string{"--api-base", server.URL, "library"}, args...)...)
		command.Env = []string{"HOME=" + home, "VROOLI_HOME=" + home, "IMAGE_TOOLS_API_BASE=" + server.URL, "NO_PROXY=127.0.0.1"}
		output, err := command.CombinedOutput()
		if (err == nil) != succeed {
			t.Fatalf("%s expected success=%t: %v %s", args[0], succeed, err, output)
		}
		return string(output)
	}
	selection := []string{"export", f.library, "--asset-ids", photo.ID, "--out", filepath.Join(home, "selection.zip")}
	run(true, selection...)
	run(false, selection...)
	run(true, "configuration-export", f.library, "--out", filepath.Join(home, "settings.json"))
	dir, preview, mappings := filepath.Join(home, "photos"), filepath.Join(home, "preview.jsonl"), filepath.Join(home, "mapping.json")
	export := []string{"data-export-download", f.library, snapshot.Run.ID, "--out", dir}
	run(false, export...)
	run(true, append(export, "--resume", "true")...)
	if downloads.Load() != 2 {
		t.Fatalf("unexpected downloads %d", downloads.Load())
	}
	if err = os.WriteFile(mappings, []byte(`{"version":1,"mappings":[{"source_folder_label":"Camera","destination_folder_id":"`+folder.ID+`"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	common := []string{destination.ID, "--package", dir, "--folder-mappings", mappings}
	run(true, append(append([]string{"data-import-preview"}, common...), "--report", preview)...)
	items, err := f.repo.Summary(f.ctx, f.owner, destination.ID)
	if err != nil || items.Active != 0 {
		t.Fatalf("preview mutated destination: %+v %v", items, err)
	}
	importFlags := append(append([]string{"data-import-apply"}, common...), "--destination-folder-id", folder.ID, "--preview-report", preview, "--review-conflicts", "preserve", "--override-conflicts", "preserve")
	interrupted := filepath.Join(home, "interrupted.jsonl")
	failure := run(false, append(importFlags, "--report", interrupted)...)
	if !strings.Contains(failure, "lost acknowledgement") {
		t.Fatalf("wrong interruption %s", failure)
	}
	receipt, err := os.ReadFile(interrupted)
	if err != nil {
		t.Fatal(err)
	}
	var row struct {
		Run string `json:"run_id"`
	}
	if err = json.Unmarshal(bytes.Split(receipt, []byte("\n"))[0], &row); err != nil || row.Run == "" {
		t.Fatalf("missing recovery ID %s %v", receipt, err)
	}
	if _, err = f.db.Exec("UPDATE photo_data_import_run SET lease_expires_at='2000-01-01T00:00:00Z' WHERE id=?", row.Run); err != nil {
		t.Fatal(err)
	}
	run(true, append(importFlags, "--run-id", row.Run, "--report", filepath.Join(home, "completed.jsonl"))...)
	if uploads.Load() != 1 || apply.Load() != 2 {
		t.Fatalf("uploads=%d apply requests=%d", uploads.Load(), apply.Load())
	}
	var private bool
	if err = f.db.QueryRow("SELECT private FROM photo_asset WHERE library_id=?", destination.ID).Scan(&private); err != nil || !private {
		t.Errorf("Private lost after transfer: %v", err)
	}
	var note string
	if err = f.db.QueryRow("SELECT note FROM photo_asset_review WHERE library_id=?", destination.ID).Scan(&note); err != nil || note != "Source note" {
		t.Fatal(note, err)
	}
	for _, table := range []string{"photo_asset", "photo_album_asset", "photo_asset_tag", "photo_imported_asset_state_evidence"} {
		var n int
		if err = f.db.QueryRow("SELECT count(*) FROM "+table+" WHERE library_id=?", destination.ID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s count=%d err=%v", table, n, err)
		}
	}
	t.Logf("Real CLI exported one photo, resumed the download and recovered %d record checkpoints after a lost response. One upload.", snapshot.Run.RecordCount)
}
