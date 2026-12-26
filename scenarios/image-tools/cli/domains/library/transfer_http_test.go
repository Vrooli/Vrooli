package library

import (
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

func TestTransferRejectsPartialAndTrailingReceipts(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"empty", ""}, {"two receipts", `{"id":"one"}{"id":"two"}`},
		{"truncated", `{"id":`}, {"oversize", `{"id":"one"}` + strings.Repeat(" ", 2<<20)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) }))
			defer s.Close()
			var out dataImportApplyRun
			if err := dataImportApplyJSON(s.Client(), "GET", s.URL, nil, &out); err == nil {
				t.Fatal("package accepted", tc.name)
			}
			if _, err := folderImportRequest[folderImportRun](t.Context(), s.Client(), s.URL, "GET", "", nil); err == nil {
				t.Fatal("folder accepted", tc.name)
			}
		})
	}
}

func TestPreviewRequiresMatchingCompleteInventory(t *testing.T) {
	p := packageTransfer{previewPath: filepath.Join(t.TempDir(), "review.jsonl"), destination: "lib", manifest: dataPackageManifest{RunID: "source", AssetCount: 2, CatalogRecordCount: 3}, mappingHash: "folders", fingerprint: "package"}
	header := `{"type":"preview","format_version":1,"destination_library_id":"lib","source_run_id":"source","folder_mappings_fingerprint":"folders","package_fingerprint":"package"}` + "\n"
	end := `{"type":"summary","complete":true,"asset_count":2,"relationship_record_count":3}` + "\n"
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"complete", header + end, true}, {"incomplete", header, false},
		{"missing fingerprint", strings.Replace(header, `,"package_fingerprint":"package"`, "", 1) + end, false},
		{"other package", strings.Replace(header, `:"package"`, `:"other"`, 1) + end, false},
		{"unknown source", strings.Replace(header, `:"source"`, `:"other"`, 1) + end, false},
		{"wrong counts", header + strings.Replace(end, ":3", ":5", 1), false},
		{"extra row", header + end + end, false}, {"unreadable", header + "[\n" + end, false},
		{"too long", header + strings.Repeat("x", 2<<20) + "\n" + end, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(p.previewPath, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			if err := p.checkPreview(); (err == nil) != tc.valid {
				t.Fatalf("expected success %v, error %v", tc.valid, err)
			}
		})
	}
}

func TestPackageResumeBindsBothRepliesToDestination(t *testing.T) {
	const get = "GET /data-import-runs/old"
	const create = "POST /data-import-runs"
	const resume = create + "/old/resume"
	for _, tc := range []struct {
		name, lookup, post string
		valid              bool
	}{
		{"resumed", "", "ok", true}, {"changed library", "other", "", false}, {"redirected lease", "", "other", false},
		{"different policy", "replace", "", false}, {"finished", "completed", "", false}, {"server failed", "error", "", false},
		{"not created yet", "missing", "ok", true}, {"no conflict choice", "no-choice", "", false},
		{"missing lease", "", "empty", false}, {"stored run changed", "asset-count", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := dataImportApplyCreateRequest{RunID: "old", FormatVersion: 2, PackageFingerprint: "package", DestinationFolderID: "camera", ReviewConflictPolicy: "preserve", OverrideConflictPolicy: "preserve"}
			if tc.lookup == "no-choice" {
				input.OverrideConflictPolicy = ""
			}
			posted := false
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				run := dataImportApplyRun{ID: "old", LibraryID: "lib", FormatVersion: 2, PackageFingerprint: "package", DestinationFolderID: "camera", ReviewConflictPolicy: "preserve", OverrideConflictPolicy: "preserve", Status: "running"}
				action := r.Method + " " + r.URL.Path
				if action == get {
					switch tc.lookup {
					case "error":
						http.Error(w, "offline", 503)
						return
					case "no-choice", "missing":
						http.NotFound(w, r)
						return
					case "other":
						run.LibraryID = "other"
					case "completed":
						run.Status = "completed"
					case "replace":
						run.ReviewConflictPolicy = "replace"
					case "asset-count":
						run.ExpectedAssetCount = 12
					}
					json.NewEncoder(w).Encode(dataImportApplyRunResponse{Run: run})
					return
				}
				want := resume
				if tc.lookup == "missing" {
					want = create
				}
				if action != want || posted || tc.post == "" {
					t.Errorf("unexpected %s", action)
				}
				posted = true
				token := "token"
				if tc.post == "empty" {
					token = ""
				}
				if tc.post == "other" {
					run.LibraryID = "other"
				}
				json.NewEncoder(w).Encode(dataImportApplyLease{Run: run, LeaseToken: token})
			}))
			defer s.Close()
			p := packageTransfer{client: s.Client(), url: s.URL, destination: "lib"}
			lease, err := p.claimRun(input, true)
			if (err == nil) != tc.valid || posted != (tc.post != "") || tc.valid && lease.LeaseToken != "token" {
				t.Fatalf("posted=%t, lease=%+v err=%v", posted, lease, err)
			}
		})
	}
}

func TestMappingFileRejectsAmbiguousDestinations(t *testing.T) {
	name := filepath.Join(t.TempDir(), "mapping.json")
	row := `{"source_folder_label":"Photos","destination_folder_id":"id"}`
	for _, body := range []string{
		`{"version":1,"mappings":[]}{}`, `{"version":2,"mappings":[]}`, `{"version":1,"wrong":[]}`,
		fmt.Sprintf(`{"version":1,"mappings":[%s,%s]}`, row, row),
		fmt.Sprintf(`{"version":1,"mappings":[%s]}`, strings.Replace(row, "Photos", "e\u0301", 1)),
		fmt.Sprintf(`{"version":1,"mappings":[%s]}`, strings.Replace(row, `:"id"`, `:" id"`, 1)),
	} {
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readDataImportFolderMappings(name); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
