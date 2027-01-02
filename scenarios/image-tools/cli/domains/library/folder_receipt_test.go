package library

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderReceiptBindsUploadToOriginal(t *testing.T) {
	dir, raw := folderSamples(t)
	root, err := openFolderRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	entries, _, err := collectFolderImportManifest(t.Context(), root, folderImportSettings{Recursive: true, PreserveHierarchy: true, AcceptedFormats: []string{"png"}})
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	for _, field := range []string{"id", "library_id", "size_bytes", "sha256"} {
		t.Run(field, func(t *testing.T) {
			receipt := map[string]any{"id": "image", "library_id": "lib", "size_bytes": len(raw), "sha256": fmt.Sprintf("%x", sha256.Sum256(raw))}
			switch field {
			case "id":
				receipt[field] = " "
			case "library_id":
				receipt[field] = "other"
			case "size_bytes":
				receipt[field] = len(raw) + 1
			case "sha256":
				receipt[field] = strings.Repeat("1", 64)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkUploadedFile(t, r, raw)
				json.NewEncoder(w).Encode(map[string]any{"asset": receipt})
			}))
			defer server.Close()
			f := folderTransfer{api: server.URL, client: server.Client(), library: "lib", folder: "camera", run: folderImportRun{ID: "upload", LeaseToken: "active"}}
			if _, err := f.uploadFile(t.Context(), root, entries[0]); err == nil {
				t.Fatalf("accepted mismatched %s", field)
			}
		})
	}
}

// The CLI may encounter several independent outcomes during a single scan.
// Failed uploads must survive checkpoints as retryable work. Skips are final.
func TestFolderImportRecordsPartialOutcomes(t *testing.T) {
	dir := t.TempDir()
	raw := samplePNG(t)
	type outcome struct {
		code                   int
		message, state, reason string
	}
	cases := []outcome{
		{415, "unsupported", "skipped", "unsupported_media"},
		{422, "excluded by this source folder's settings", "skipped", "excluded_by_settings"},
		{422, "cannot decode", "failed", "invalid_image"},
		{413, "too large", "failed", "too_large"},
		{503, "try later", "failed", "upload_failed"},
	}
	for i := 0; i < 10; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.png", i)), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var batchSizes []int
	var terminal string
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, catalogPath+"/lib")
		switch r.Method + " " + path {
		case "GET /folders":
			fmt.Fprint(w, `{"folders":[{"id":"camera","settings":{"preserve_hierarchy":true}}]}`)
		case "POST /folders/camera/reconciliations":
			fmt.Fprint(w, `{"id":"scan","library_id":"lib","source_folder_id":"camera","expected_item_count":10,"lease_token":"pending"}`)
		case "POST /folders/camera/reconciliations/scan/complete":
			fmt.Fprint(w, `{"id":"scan","library_id":"lib","source_folder_id":"camera","expected_item_count":10,"status":"completed"}`)
		case "POST /folders/camera/reconciliations/scan/items", "POST /runs/upload/items":
			w.WriteHeader(204)
		case "POST /folders/camera/runs":
			fmt.Fprint(w, `{"id":"upload","library_id":"lib","source_folder_id":"camera","lease_token":"new"}`)
		case "POST /runs/upload/start":
			fmt.Fprint(w, `{"run_id":"upload","lease_token":"active"}`)
		case "POST /import":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
				return
			}
			defer r.MultipartForm.RemoveAll()
			name := r.FormValue("relative_path")
			if len(name) != 5 || name[0] < '0' || name[0] > '9' {
				t.Errorf("unexpected name %q", name)
				return
			}
			row := cases[int(name[0]-'0')%len(cases)]
			http.Error(w, row.message, row.code)
		case "PATCH /runs/upload/items":
			var patch struct {
				Items []map[string]string
				Lease string `json:"lease_token"`
			}
			if err := json.NewDecoder(r.Body).Decode(&patch); err != nil || patch.Lease != "active" {
				t.Error(patch, err)
				return
			}
			start := len(batchSizes) * 8
			batchSizes = append(batchSizes, len(patch.Items))
			for i, item := range patch.Items {
				want := cases[(start+i)%len(cases)]
				if item["relative_path"] != fmt.Sprintf("%d.png", start+i) || item["state"] != want.state || item["outcome_code"] != want.reason || strings.Contains(item["error"], dir) {
					t.Errorf("wrong checkpoint %v", item)
				}
			}
		case "PATCH /runs/upload":
			var end map[string]string
			if err := json.NewDecoder(r.Body).Decode(&end); err != nil {
				t.Error(err)
			}
			terminal = end["status"]
		default:
			t.Errorf("unexpected %s %s", r.Method, path)
			w.WriteHeader(400)
		}
	})
	output, err := f.run(t, "folder-import", args{"library-id": "lib", "folder-id": "camera", "source-dir": dir}, nil)
	if err == nil || !strings.Contains(err.Error(), "upload") || terminal != "failed" || fmt.Sprint(batchSizes) != "[8 2]" || !strings.Contains(output, "4 skipped, 6 failed") {
		t.Fatalf("out=%s err=%v terminal=%q checkpoints=%v", output, err, terminal, batchSizes)
	}
}

func TestFolderRelinkOnlyFingerprintsTheDestination(t *testing.T) {
	dir, raw := folderSamples(t)
	old := "old/frame.png"
	to := "Summer/scene.png"
	var requests int
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch r.Method + " " + strings.TrimPrefix(r.URL.Path, catalogPath+"/lib") {
		case "GET /folders":
			fmt.Fprint(w, `{"folders":[{"id":"camera","settings":{"preserve_hierarchy":false}}]}`)
		case "POST /folders/camera/relink":
			var link map[string]any
			data, err := io.ReadAll(r.Body)
			if err != nil || json.Unmarshal(data, &link) != nil || len(link) != 5 || link["from_relative_path"] != old || link["to_relative_path"] != flattenedFolderImportPath(to) || link["sha256"] != fmt.Sprintf("%x", sha256.Sum256(raw)) || link["size_bytes"] != float64(len(raw)) || strings.Contains(string(data), dir) {
				t.Errorf("relink %s %v", data, err)
			}
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	for _, tc := range []struct {
		from, to string
		valid    bool
	}{
		{"../old.png", to, false}, {old, "../outside.png", false}, {old, "Summer", false}, {old, "missing.png", false}, {old, to, true},
	} {
		_, err := f.run(t, "folder-relink", args{"library-id": "lib", "folder-id": "camera", "source-dir": dir, "from-relative-path": tc.from, "to-relative-path": tc.to}, nil)
		if (err == nil) != tc.valid {
			t.Errorf("from=%q to=%q err=%v", tc.from, tc.to, err)
		}
	}
	if requests != 2 {
		t.Errorf("received %d requests", requests)
	}
}

func TestCanceledScanDoesNotWriteNewHistory(t *testing.T) {
	f := folderTransfer{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := f.unavailable(ctx, os.ErrNotExist); err != os.ErrNotExist {
		t.Fatal(err)
	}
	if err := f.unavailable(t.Context(), io.ErrUnexpectedEOF); err != io.ErrUnexpectedEOF {
		t.Fatal(err)
	}
}
