package library

import (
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

// The comparison must never publish an apparently complete preview of an
// incomplete export. Errors before the first comparison remain local.
func TestBrokenPackagesLeaveNoPreview(t *testing.T) {
	client := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input reached %s", r.URL)
		http.Error(w, "unexpected", 500)
	})
	const header = `{"format":"image-tools-photo-data-export","format_version":2,"run_id":"r","assets_file":"assets.jsonl","catalog_records_file":"catalog-records.jsonl","configuration_file":"collection-configuration.json","package_complete":true,"asset_count":1}`
	for _, tc := range []struct{ problem, part, body string }{
		{"missing manifest", "manifest.json", "missing"},
		{"empty manifest", "manifest.json", ""},
		{"truncated manifest", "manifest.json", "{"},
		{"trailing input", "manifest.json", header + "{}"},
		{"unknown schema", "manifest.json", strings.Replace(header, "version\":2", "version\":42", 1)},
		{"unreasonable count", "manifest.json", strings.Replace(header, "count\":1", "count\":5000001", 1)},
		{"missing records", "catalog-records.jsonl", "missing"},
		{"invalid record", "catalog-records.jsonl", "{}"},
		{"unreadable record", "catalog-records.jsonl", "{"},
		{"invalid settings", "collection-configuration.json", "{"},
		{"empty inventory", "assets.jsonl", ""},
		{"invalid media", "assets.jsonl", "{}"},
		{"broken inventory", "assets.jsonl", "{"},
	} {
		t.Run(tc.problem, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{"manifest.json": header, "assets.jsonl": "", "catalog-records.jsonl": "", "collection-configuration.json": "{}"}
			files[tc.part] = tc.body
			for name, body := range files {
				if body != "missing" {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			report := filepath.Join(t.TempDir(), "preview")
			_, err := client.run(t, "data-import-preview", args{"library-id": "home"}, args{"package": dir, "report": report})
			if err == nil {
				t.Fatal("accepted broken input")
			}
			if _, err = os.Stat(report); !os.IsNotExist(err) {
				t.Fatalf("partial report left behind: %v", err)
			}
		})
	}
}

func TestPackagePreflightDistinguishesOriginalFailures(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "photos"), 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	asset := dataPackageAsset{SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("right"))), SizeBytes: 5, Format: "png"}
	target := filepath.Join(dir, asset.filename())
	for _, state := range []string{"missing", "size_conflict", "digest_conflict", "verified", "unavailable"} {
		switch state {
		case "size_conflict", "digest_conflict", "verified":
			value := map[string]string{"size_conflict": "old", "digest_conflict": "wrong", "verified": "right"}[state]
			if err := os.WriteFile(target, []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		case "unavailable":
			if err := os.Rename(target, target+".moved"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target+".moved", target); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := verifyPackageOriginal(root, asset); got != state || err != nil {
			t.Fatalf("expected %s got %s, %v", state, got, err)
		}
	}
}

func TestIncompleteReconciliationCannotStartAnImport(t *testing.T) {
	for _, failure := range []string{"rejected item", "wrong scan", "incomplete", "wrong count"} {
		t.Run(failure, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				run := folderReconciliationRun{ID: "scan", SourceFolderID: "cam", LibraryID: "home", LeaseToken: "token", ExpectedItemCount: 1}
				switch filepath.Base(r.URL.Path) {
				case "items":
					if failure == "rejected item" {
						http.Error(w, "conflict", 409)
						return
					}
					io.WriteString(w, "{}")
					return
				case "complete":
					run.Status = "completed"
					switch failure {
					case "wrong scan":
						run.ID = "other"
					case "incomplete":
						run.Status = "scanning"
					case "wrong count":
						run.ExpectedItemCount = 0
					default:
						t.Error("completed a rejected scan")
					}
				}
				json.NewEncoder(w).Encode(run)
			}))
			defer server.Close()
			f := folderTransfer{library: "home", folder: "cam", api: server.URL, client: server.Client()}
			if _, err := f.compare(t.Context(), []folderReconciliationScanItem{{Disposition: "importable"}}); err == nil {
				t.Fatal("accepted incomplete reconciliation")
			}
		})
	}
}
