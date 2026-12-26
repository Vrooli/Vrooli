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

// A response for another manifest must not trigger any upload, including
// when its length happens to agree with the selected folder.
func TestFolderResumeChecksEverySavedPath(t *testing.T) {
	dir, raw := folderSamples(t)
	for _, tc := range []struct {
		name, state, second string
		ok                  bool
	}{
		{"failed", "failed", "Summer/scene.png", true},
		{"pending", "pending", "Summer/scene.png", true},
		{"path substituted", "pending", "Summer/other.png", false},
		{"duplicate", "pending", "Summer/skip.png", false},
		{"traversal", "pending", "../scene.png", false},
		{"unknown state", "lost", "Summer/scene.png", false},
		{"missing", "pending", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var uploaded, leased, finished int
			f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + strings.TrimPrefix(r.URL.Path, catalogPath+"/lib") {
				case "GET /runs/upload":
					io.WriteString(w, `{"id":"upload","library_id":"lib","source_folder_id":"camera","status":"failed","settings":{"recursive":true,"preserve_hierarchy":true}}`)
				case "POST /folders/camera/reconciliations":
					io.WriteString(w, `{"id":"scan","library_id":"lib","source_folder_id":"camera","expected_item_count":3,"lease_token":"claim"}`)
				case "POST /folders/camera/reconciliations/scan/items":
					w.WriteHeader(204)
				case "POST /folders/camera/reconciliations/scan/complete":
					io.WriteString(w, `{"id":"scan","library_id":"lib","source_folder_id":"camera","expected_item_count":3,"status":"completed"}`)
				case "POST /runs/upload/resume-check":
					var body struct {
						Total      int `json:"total_count"`
						Candidates []folderImportCandidate
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Total != 2 || len(body.Candidates) != 2 {
						t.Error(body, err)
					}
					w.WriteHeader(204)
				case "GET /runs/upload/items":
					if r.URL.Query().Get("cursor") == "" {
						io.WriteString(w, `{"items":[{"state":"skipped","relative_path":"Summer/skip.png"}],"next_cursor":"second page"}`)
					} else if r.URL.Query().Get("cursor") != "second page" {
						t.Error("cursor changed")
						w.WriteHeader(400)
					} else if tc.second == "" {
						io.WriteString(w, `{"items":[]}`)
					} else {
						json.NewEncoder(w).Encode(folderImportRunItemsPage{Items: []folderImportRunItem{{RelativePath: tc.second, State: tc.state}}})
					}
				case "POST /runs/upload/resume":
					leased++
					io.WriteString(w, `{"lease_token":"active","run_id":"upload"}`)
				case "POST /import":
					uploaded++
					checkUploadedFile(t, r, raw)
					fmt.Fprintf(w, `{"asset":{"id":"new","library_id":"lib","size_bytes":%d,"sha256":"%x"}}`, len(raw), sha256.Sum256(raw))
				case "PATCH /runs/upload":
					data, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					checkFinish(t, data)
					finished++
					w.WriteHeader(204)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL)
					w.WriteHeader(400)
				}
			})
			_, err := f.run(t, "folder-import", args{"library-id": "lib", "folder-id": "camera", "source-dir": dir}, args{"resume-run": "upload"})
			want := 0
			if tc.ok {
				want = 1
			}
			if (err == nil) != tc.ok || leased != want || uploaded != want || finished != want {
				t.Fatalf("lease=%d uploads=%d finish=%d err=%v", leased, uploaded, finished, err)
			}
		})
	}
}

func TestFolderRunRejectsIncorrectClaims(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reply  string
		status int
		step   string
	}{
		{"wrong run", `{"id":"else","library_id":"lib","source_folder_id":"camera"}`, 200, "load"},
		{"wrong source", `{"id":"run","library_id":"lib","source_folder_id":"other"}`, 200, "load"},
		{"other library", `{"id":"run","library_id":"else","source_folder_id":"camera"}`, 200, "load"},
		{"unknown run", "not found", 404, "load"},
		{"other lease", `{"run_id":"else","lease_token":"wrong"}`, 200, "resume"},
		{"lease in use", "busy", 409, "resume"},
		{"empty lease", `{"run_id":"run","lease_token":""}`, 200, "resume"},
		{"folder disappeared", `{"folders":[]}`, 200, "lookup"},
		{"list unavailable", "offline", 503, "lookup"},
		{"no scan lease", `{"id":"scan"}`, 200, "scan"},
		{"no scan", "offline", 503, "scan"},
		{"unrelated import", `{"id":"run","source_folder_id":"else","library_id":"lib","lease_token":"wrong"}`, 200, "start"},
		{"no import", "offline", 503, "start"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.reply)
			}))
			defer server.Close()
			f := folderTransfer{api: server.URL, client: server.Client(), library: "lib", folder: "camera", run: folderImportRun{ID: "run"}}
			var err error
			switch tc.step {
			case "load":
				err = f.load(t.Context(), "run")
			case "lookup":
				err = f.load(t.Context(), "")
			case "scan":
				_, err = f.compare(t.Context(), nil)
			case "start":
				err = f.start(t.Context(), nil)
			case "resume":
				err = f.acquire(t.Context(), "resume")
			}
			if err == nil || calls != 1 || f.run.LeaseToken != "" {
				t.Error(err, calls, f.run)
			}
		})
	}
}

func TestFolderScanKeepsExclusionsDistinctFromFailures(t *testing.T) {
	dir, raw := folderSamples(t)
	for name, data := range map[string][]byte{"empty.png": nil, "broken.jpg": []byte("text"), "new.png": raw} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := openFolderRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	entries, items, err := collectFolderImportManifest(t.Context(), root, folderImportSettings{PreserveHierarchy: true, AcceptedFormats: []string{"jpeg"}})
	if err != nil || len(entries) != 0 || len(items) != 6 {
		t.Fatal(entries, items, err)
	}
	expected := map[string]string{"new.png": "excluded_by_settings", "Summer/scene.png": "excluded_by_settings", "Summer/skip.png": "excluded_by_settings", "broken.jpg": "unsupported_format", "notes.txt": "unsupported_media", "empty.png": "empty_file"}
	for _, item := range items {
		if item.OutcomeCode != expected[item.RelativePath] || item.SHA256 != "" {
			t.Error(item)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := collectFolderImportManifest(ctx, root, folderImportSettings{}); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := openFolderRoot(""); err == nil {
		t.Fatal("empty folder selected working directory")
	}
}
