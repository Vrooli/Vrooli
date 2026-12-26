package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func samplePNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func folderSamples(t *testing.T) (string, []byte) {
	t.Helper()
	root, raw := t.TempDir(), samplePNG(t)
	if err := os.Mkdir(filepath.Join(root, "Summer"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"Summer/scene.png": raw, "Summer/skip.png": raw, "notes.txt": []byte("metadata")} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root, raw
}

func TestFolderScanRefusesSymlinks(t *testing.T) {
	root, _ := folderSamples(t)
	if err := os.Symlink(filepath.Join(root, "Summer"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	scan, err := openFolderRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer scan.Close()
	_, _, err = collectFolderImportManifest(t.Context(), scan, folderImportSettings{Recursive: true})
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatal(err)
	}
	if _, err = openFolderFile(scan, "link/scene.png"); err == nil {
		t.Fatal("opened a linked destination")
	}
	if _, err = openFolderRoot(filepath.Join(root, "link")); err == nil {
		t.Fatal("followed a linked root")
	}
}

func TestFolderUploadRejectsChangedBytesBeforeTransfer(t *testing.T) {
	root, raw := folderSamples(t)
	scan, err := openFolderRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer scan.Close()
	entries, _, err := collectFolderImportManifest(t.Context(), scan, folderImportSettings{Recursive: true, IncludePatterns: []string{"**/scene.png"}})
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	file := filepath.Join(root, "Summer", "scene.png")
	raw[12] ^= 1
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	stamp := entries[0].Candidate.SourceModifiedAt
	if err = os.Chtimes(file, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	f := folderTransfer{}
	if _, err = f.uploadFile(t.Context(), scan, entries[0]); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
}

func TestFolderImportHonorsScopeAndUsesNewLease(t *testing.T) {
	root, raw := folderSamples(t)
	received := make(chan string, 8)
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		endpoint := strings.TrimPrefix(r.URL.Path, catalogPath+"/lib")
		if endpoint == "/import" {
			checkUploadedFile(t, r, raw)
			received <- "upload"
			_, _ = fmt.Fprintf(w, `{"asset":{"id":"image","library_id":"lib","size_bytes":%d,"sha256":"%x"}}`, len(raw), sha256.Sum256(raw))
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || bytes.Contains(body, []byte(root)) {
			t.Errorf("source directory leaked into request %q, err=%v", body, err)
		}
		response := folderCommandResponse(t, received, r.Method+" "+endpoint, body, raw)
		_, _ = io.WriteString(w, response)
	})
	output, err := f.run(t, "folder-import", args{"library-id": "lib", "folder-id": "camera", "source-dir": root}, nil)
	if err != nil || !strings.Contains(output, "1 imported") {
		t.Fatalf("output %s, err %v", output, err)
	}
	close(received)
	var sequence []string
	for action := range received {
		sequence = append(sequence, action)
	}
	if strings.Join(sequence, ",") != "scan,manifest,upload,finish" {
		t.Fatal(sequence)
	}
}

func checkUploadedFile(t *testing.T, r *http.Request, raw []byte) {
	t.Helper()
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		t.Error(err)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, _, err := r.FormFile("file")
	if err != nil {
		t.Error(err)
		return
	}
	defer file.Close()
	got, err := io.ReadAll(file)
	if err != nil || !bytes.Equal(got, raw) || r.FormValue("relative_path") != "Summer/scene.png" || r.FormValue("lease_token") != "active" || r.FormValue("source_folder_id") != "camera" || r.FormValue("import_run_id") != "upload" {
		t.Errorf("invalid upload %v, err %v", r.Form, err)
	}
}

func folderCommandResponse(t *testing.T, received chan<- string, request string, body, raw []byte) string {
	t.Helper()
	const scan = "POST /folders/camera/reconciliations"
	switch request {
	case "GET /folders":
		return `{"folders":[{"id":"camera","settings":{"recursive":true,"preserve_hierarchy":true,"exclude_patterns":["**/skip.png"],"accepted_formats":["png"]}}]}`
	case scan:
		return `{"id":"scan","library_id":"lib","source_folder_id":"camera","expected_item_count":3,"lease_token":"scan-lease"}`
	case scan + "/scan/items":
		checkScanItems(t, body)
		received <- "scan"
	case scan + "/scan/complete":
		return `{"id":"scan","library_id":"lib","source_folder_id":"camera","expected_item_count":3,"status":"completed","added_count":1,"excluded_count":1,"unsupported_count":1}`
	case "POST /folders/camera/runs":
		return `{"id":"upload","source_folder_id":"camera","library_id":"lib","lease_token":"preparing"}`
	case "POST /runs/upload/items":
		checkManifest(t, body, raw)
		received <- "manifest"
	case "POST /runs/upload/start":
		return `{"run_id":"upload","lease_token":"active"}`
	case "PATCH /runs/upload":
		checkFinish(t, body)
		received <- "finish"
	default:
		t.Errorf("unexpected %s: %s", request, body)
	}
	return "{}"
}

func checkScanItems(t *testing.T, body []byte) {
	var scan struct {
		Items []folderReconciliationScanItem
	}
	if err := json.Unmarshal(body, &scan); err != nil || len(scan.Items) != 3 {
		t.Errorf("scan %s: %v", body, err)
		return
	}
	for i, expected := range []string{"importable", "excluded", "unsupported"} {
		if scan.Items[i].Disposition != expected {
			t.Errorf("scan %s", body)
		}
	}
}

func checkManifest(t *testing.T, body, raw []byte) {
	var payload struct {
		Candidates []folderImportCandidate
		Token      string `json:"lease_token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || len(payload.Candidates) != 1 || payload.Candidates[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) || payload.Token != "preparing" {
		t.Errorf("manifest %s, error %v", body, err)
	}
}

func checkFinish(t *testing.T, body []byte) {
	if !bytes.Contains(body, []byte(`"status":"completed"`)) || !bytes.Contains(body, []byte(`"lease_token":"active"`)) {
		t.Errorf("finish %s", body)
	}
}

func TestFolderScanRecognizesPlayableVideoContainers(t *testing.T) {
	path := t.TempDir()
	for format, header := range map[string]string{
		"mp4":  "\x00\x00\x00\x18ftypisom",
		"mov":  "\x00\x00\x00\x18ftypqt  ",
		"webm": "\x1a\x45\xdf\xa3\x9f\x42\x82\x84webm",
	} {
		name := filepath.Join(path, "clip."+format)
		if err := os.WriteFile(name, []byte(header), 0600); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := readFolderImportFormat(file)
		file.Close()
		if err != nil || got != format {
			t.Errorf("%s detected as %q: %v", format, got, err)
		}
	}
}

func TestMissingFolderRecordsUnavailableWithoutInventingMissingPhotos(t *testing.T) {
	recorded := false
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, catalogPath+"/lib") {
		case "/folders":
			_, _ = io.WriteString(w, `{"folders":[{"id":"camera"}]}`)
		case "/folders/camera/reconciliations/unavailable":
			var outcome map[string]string
			if err := json.NewDecoder(r.Body).Decode(&outcome); err != nil || outcome["reason_code"] != "unavailable" || len(outcome) != 1 {
				t.Errorf("invalid unavailable record %+v: %v", outcome, err)
			}
			recorded = true
			_, _ = io.WriteString(w, `{"id":"history"}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	_, err := f.run(t, "folder-reconcile", args{"library-id": "lib", "folder-id": "camera", "source-dir": filepath.Join(t.TempDir(), "absent")}, nil)
	if !recorded || err == nil || !strings.Contains(err.Error(), "history") {
		t.Fatalf("recorded=%t, err=%v", recorded, err)
	}
}

func TestFolderResumePropagatesFinishConflict(t *testing.T) {
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + strings.TrimPrefix(r.URL.Path, catalogPath+"/lib") {
		case "GET /runs/done":
			_, _ = io.WriteString(w, `{"id":"done","library_id":"lib","source_folder_id":"camera","status":"completed","settings":{"suggest_categories_on_import":true}}`)
		case "GET /runs/done/items":
			_, _ = io.WriteString(w, `{"items":[{"relative_path":"single.png","state":"imported","asset_id":"asset","category_state":"pending"}]}`)
		case "POST /runs/done/category-lease":
			_, _ = io.WriteString(w, `{"run_id":"done","lease_token":"t"}`)
		case "PATCH /runs/done/category-tasks":
			http.Error(w, "task failed", 500)
		case "PATCH /runs/done":
			http.Error(w, "lease expired", 409)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	out, err := f.run(t, "folder-import", args{"library-id": "lib", "folder-id": "camera", "source-dir": "nonexistent"}, args{"resume-run": "done"})
	if err == nil || !strings.Contains(err.Error(), "409") || strings.Contains(out, "finished") {
		t.Fatalf("out=%s, err=%v", out, err)
	}
}

func TestFolderManifestBatchAndPaging(t *testing.T) {
	entries := make([]folderImportEntry, 501)
	for n := range entries {
		entries[n].Candidate = folderImportCandidate{RelativePath: fmt.Sprintf("day/%d.png", n), SizeBytes: 8}
	}
	counts := make(chan int, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var payload struct{ Candidates []folderImportCandidate }
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			counts <- len(payload.Candidates)
			w.WriteHeader(204)
			return
		}
		_, _ = io.WriteString(w, `{"next_cursor":"stale"}`)
	}))
	defer server.Close()
	transfer := folderTransfer{client: server.Client(), api: server.URL, library: "lib", run: folderImportRun{ID: "run", LeaseToken: "token"}}
	if err := transfer.manifest(t.Context(), entries, false); err != nil {
		t.Fatal(err)
	}
	if len(counts) != 2 || <-counts != 500 || <-counts != 1 {
		t.Fatal("wrong manifest batch sizes")
	}
	if _, err := transfer.retries(t.Context(), entries); err == nil || !strings.Contains(err.Error(), "cursor") {
		t.Fatal(err)
	}
}
