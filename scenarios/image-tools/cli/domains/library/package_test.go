package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The portable CLI package is also consumed by previous installations. It
// remains separate from the one-file backup used when replacing a machine.
func TestPortablePackageDownloadPreviewApply(t *testing.T) {
	data := samplePNG(t)
	sha := fmt.Sprintf("%x", sha256.Sum256(data))
	key := "sha256:" + sha
	const id = "12121212-3456-4444-8765-1234567890ab"
	const source = "/lib/data-exports/from"
	const dest = "/fresh"
	const apply = dest + "/data-import-runs"
	now := time.Now().UTC()
	var runID string
	uploaded, finished := false, false
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, catalogPath)
		write := func(value any) {
			if err := json.NewEncoder(w).Encode(value); err != nil {
				t.Error(err)
			}
		}
		read := func(target any) {
			if err := json.NewDecoder(r.Body).Decode(target); err != nil {
				t.Error(err)
			}
		}
		switch path {
		case source:
			write(map[string]any{"run": exportDownloadRun{ID: "from", LibraryID: "lib", FormatVersion: 1, CatalogSnapshotVersion: 1, RecordCount: 1, Status: "snapshot_ready", LibraryName: "My photos", Timezone: "UTC", Total: 1, CreatedAt: now}})
		case source + "/configuration":
			write(map[string]any{"format": "image-tools-photo-library-configuration", "schema_version": 1})
		case source + "/records":
			write(map[string]any{"records": []dataPackageRecord{{AssetKey: key, Kind: "album", Payload: json.RawMessage(`{"label":"Summer","normalized_label":"summer","added_at":"2026-06-01T10:00:00Z"}`)}}})
		case source + "/items":
			write(exportDownloadPage{Items: []exportDownloadItem{{AssetID: id, dataPackageAsset: dataPackageAsset{SHA256: sha, SizeBytes: int64(len(data)), MediaKind: "image", MediaType: "image/png", Format: "png", Width: 8, Height: 8, Orientation: 1, Metadata: json.RawMessage("{}"), ImportedAt: now, RelativePath: "scene.png", LifecycleState: "trashed"}}}})
		case source + "/items/" + id + "/original":
			_, _ = w.Write(data)
		case dest + "/data-import-preview":
			var req struct {
				Items   []dataImportPreviewItem
				Records []dataImportApplyRecord
			}
			read(&req)
			response := dataImportPreviewResponse{LocalVerification: "client_reported", DestinationObservation: "best_effort_during_preview"}
			for _, item := range req.Items {
				if item.AssetKey != key || item.LocalStatus != "verified" {
					t.Errorf("unverified preview %+v", item)
				}
				response.Items = append(response.Items, dataImportPreviewResult{AssetKey: key, Outcome: "new"})
			}
			for _, ref := range req.Records {
				response.Relationships = append(response.Relationships, dataImportRelationshipReport{RecordSequence: ref.RecordSequence, AssetKey: ref.AssetKey, RecordKind: ref.Kind, ReferenceKind: "album", ReferenceLabel: "Summer", Outcome: "will_create_reference"})
			}
			write(response)
		case apply:
			var req dataImportApplyCreateRequest
			read(&req)
			if req.RunID == "" || req.ExpectedAssetCount != 1 || req.ExpectedRecordCount != 1 || req.DestinationFolderID != "camera" || req.ReviewConflictPolicy != "preserve" || req.OverrideConflictPolicy != "preserve" {
				t.Errorf("bad import request %+v", req)
			}
			runID = req.RunID
			write(dataImportApplyLease{Run: dataImportApplyRun{ID: req.RunID, LibraryID: "fresh", Status: "running", FormatVersion: 2, ReviewConflictPolicy: "preserve", OverrideConflictPolicy: "preserve", PackageFingerprint: req.PackageFingerprint, DestinationFolderID: "camera", ExpectedAssetCount: 1, ExpectedRecordCount: 1}, LeaseToken: "lease"})
		case apply + "/" + runID + "/assets":
			var req dataImportApplyAssetBatch
			read(&req)
			if len(req.Items) != 1 || req.Items[0].AssetKey != key || req.LeaseToken != "lease" {
				t.Errorf("bad asset checkpoint %+v", req)
			}
			write(dataImportApplyAssetResponse{Items: []dataImportApplyAssetState{{dataImportApplyAssetManifestItem: req.Items[0], State: "pending"}}})
		case dest + "/import":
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
			if err != nil || !bytes.Equal(got, data) || r.FormValue("asset_key") != key || r.FormValue("lease_token") != "lease" {
				t.Errorf("uploaded wrong bytes or identity: %v", err)
			}
			uploaded = true
			write(map[string]any{"asset": map[string]any{"id": id, "library_id": "fresh", "sha256": sha, "size_bytes": len(data)}})
		case apply + "/" + runID + "/records":
			var req dataImportApplyRecordBatch
			read(&req)
			if !uploaded || len(req.Records) != 1 || req.Records[0].Kind != "album" || req.LeaseToken != "lease" {
				t.Errorf("incorrect record import %+v", req)
			}
			write(dataImportApplyResponse{Results: []dataImportApplyRecordResult{{AssetKey: key, Kind: "album", RecordSequence: 1, Outcome: "applied"}}})
		case apply + "/" + runID + "/finish":
			finished = true
			write(map[string]bool{"complete": true})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	})
	dir := t.TempDir()
	pkg, review, result := filepath.Join(dir, "backup"), filepath.Join(dir, "review.jsonl"), filepath.Join(dir, "result.jsonl")
	if _, err := f.run(t, "data-export-download", args{"library-id": "lib", "run-id": "from"}, args{"out": pkg}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(pkg, "photos", sha+".png")
	if raw, err := os.ReadFile(file); err != nil || !bytes.Equal(raw, data) {
		t.Fatal("exported original mismatch", err)
	}
	if _, err := f.run(t, "data-import-preview", args{"library-id": "fresh"}, args{"package": pkg, "report": review}); err != nil {
		t.Fatal(err)
	}
	if runID != "" || uploaded || finished {
		t.Fatal("preview mutated library")
	}
	flags := args{"package": pkg, "destination-folder-id": "camera", "preview-report": review, "report": result, "review-conflicts": "preserve", "override-conflicts": "preserve"}
	records := filepath.Join(pkg, "catalog-records.jsonl")
	recordSource, err := os.ReadFile(records)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(records, bytes.ReplaceAll(recordSource, []byte("Summer"), []byte("Winter")), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.run(t, "data-import-apply", args{"library-id": "fresh"}, flags); err == nil || runID != "" || uploaded {
		t.Fatalf("changed catalog applied: %v", err)
	}
	if err = os.WriteFile(records, recordSource, 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := os.ReadFile(review)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(review, append(preview, []byte("{}\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.run(t, "data-import-apply", args{"library-id": "fresh"}, flags); err == nil || runID != "" {
		t.Fatalf("trailing report rows accepted: %v", err)
	}
	if err = os.WriteFile(review, preview, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(t, "data-import-apply", args{"library-id": "fresh"}, flags); err != nil {
		t.Fatal(err)
	}
	if !uploaded || !finished {
		t.Fatal("missing upload or finish")
	}
	if raw, err := os.ReadFile(result); err != nil || !bytes.Contains(raw, []byte(`"complete":true`)) || !bytes.Contains(raw, []byte(`"outcome":"applied"`)) {
		t.Fatalf("invalid report %s: %v", raw, err)
	}
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	flags["report"] = filepath.Join(dir, "changed.jsonl")
	prior := runID
	if _, err := f.run(t, "data-import-apply", args{"library-id": "fresh"}, flags); err == nil || prior != runID {
		t.Fatal("changed media was imported", err)
	}
}

func TestPortableResumeRejectsDifferentFolderDestination(t *testing.T) {
	// A resume must bind the original folder choices even if a later preview
	// was issued against the same source and the same default folder.
	f := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/resume") {
			t.Error("accepted a different folder mapping")
			w.WriteHeader(500)
			return
		}
		io.WriteString(w, `{"run":{"id":"same","library_id":"lib","format_version":2,"package_fingerprint":"package","destination_folder_id":"inbox","review_conflict_policy":"preserve","override_conflict_policy":"preserve","status":"running","folder_mappings":[{"source_folder_label":"Camera","destination_folder_id":"before"}]}}`)
	})
	client := http.DefaultClient
	change := dataImportApplyCreateRequest{RunID: "same", PackageFingerprint: "package", DestinationFolderID: "inbox", FolderMappings: []dataImportApplyFolderMapping{{"Camera", "after"}}}
	p := packageTransfer{client: client, url: f.core.APIOverride, destination: "lib"}
	_, err := p.claimRun(change, true)
	if err == nil {
		t.Fatal("mismatched mappings resumed")
	}
}

func TestPortableResumeLeavesLinkedFilesUntouched(t *testing.T) {
	dir := t.TempDir()
	unrelated := filepath.Join(dir, "unrelated")
	if err := os.WriteFile(unrelated, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "export.json")
	if err := os.Symlink(unrelated, out+".tmp"); err != nil {
		t.Skip(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	d := packageDownload{root: root}
	if err := d.writeJSON(filepath.Base(out), "download"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(unrelated); err != nil || string(data) != "unchanged" {
		t.Fatalf("resume overwrote unrelated file %s: %v", data, err)
	}
}
