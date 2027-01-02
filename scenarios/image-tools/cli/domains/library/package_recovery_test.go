package library

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapptest"
)

// A failed second page leaves the first original available for resume.
// The completed package must still have a mapping for every location.
func TestPortableResumePagesAndMapFolders(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "bundle")
	mapping := filepath.Join(dir, "folders.json")
	receipt := filepath.Join(dir, "observations.jsonl")
	data := samplePNG(t)
	sha := fmt.Sprintf("%x", sha256.Sum256(data))
	const id = "22c74684-f7fb-447c-be71-28e2d635f42f"
	const base = "/one/data-exports/saved"
	var attempts, reads atomic.Int32
	client := newLibraryCommands(t, func(w http.ResponseWriter, r *http.Request) {
		write := func(v any) {
			if err := json.NewEncoder(w).Encode(v); err != nil {
				t.Error(err)
			}
		}
		switch strings.TrimPrefix(r.URL.Path, catalogPath) {
		case base:
			write(map[string]any{"run": exportDownloadRun{ID: "saved", LibraryID: "one", FormatVersion: 1, CatalogSnapshotVersion: 1, RecordCount: 2, Status: "snapshot_ready", Total: 1}})
		case base + "/configuration":
			io.WriteString(w, `{"schema_version":1}`)
		case base + "/items":
			write(exportDownloadPage{Items: []exportDownloadItem{{AssetID: id, dataPackageAsset: dataPackageAsset{
				SHA256: sha, SizeBytes: int64(len(data)), Format: "png", MediaKind: "image", MediaType: "image/png", Metadata: json.RawMessage("{}"),
				ImportedAt: time.Now().UTC(), LifecycleState: "active", Private: true,
			}}}})
		case base + "/items/" + id + "/original":
			reads.Add(1)
			w.Write(data)
		case base + "/records":
			folder, next := "Camera", "page2"
			if r.URL.Query().Get("cursor") == "page2" {
				if attempts.Add(1) == 1 {
					http.Error(w, "interrupted page", 503)
					return
				}
				folder, next = "Archive", ""
			}
			payload, _ := json.Marshal(map[string]any{"folder_label": folder, "folder_archived": false, "relative_path": "picture.png", "source_modified_at": "", "imported_at": ""})
			write(exportDownloadPage{NextCursor: next, Records: []dataPackageRecord{{AssetKey: "sha256:" + sha, Kind: "location", Payload: payload}}})
		case "/one/data-import-preview":
			var request struct {
				Items    []dataImportPreviewItem
				Records  []dataImportApplyRecord
				Mappings []dataImportApplyFolderMapping `json:"folder_mappings"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			response := dataImportPreviewResponse{DestinationObservation: "best_effort_during_preview", LocalVerification: "client_reported"}
			for _, item := range request.Items {
				response.Items = append(response.Items, dataImportPreviewResult{AssetKey: item.AssetKey, Outcome: "already_present", DestinationID: "prior"})
			}
			if len(request.Records) > 0 && len(request.Mappings) != 2 {
				t.Error("missing mapped folders")
			}
			for _, ref := range request.Records {
				response.Relationships = append(response.Relationships, dataImportRelationshipReport{AssetKey: ref.AssetKey, RecordSequence: ref.RecordSequence, RecordKind: ref.Kind, ReferenceKind: "folder", Outcome: "preflight_valid"})
			}
			write(response)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	ids := args{"library-id": "one", "run-id": "saved"}
	download := args{"out": pkg}
	if _, err := client.run(t, "data-export-download", ids, download); err == nil || !strings.Contains(err.Error(), "interrupted page") {
		t.Fatalf("unexpected interruption %v", err)
	}
	download["resume"] = "true"
	if _, err := client.run(t, "data-export-download", ids, download); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 1 || attempts.Load() != 2 {
		t.Fatalf("%d original downloads, %d final pages", reads.Load(), attempts.Load())
	}
	if _, err := client.run(t, "data-export-download", ids, download); err == nil {
		t.Fatal("reopened a complete package")
	}
	flags := args{"package": pkg, "report": receipt, "folder-mappings": mapping}
	const first = `{"source_folder_label":"Camera","destination_folder_id":"inbox"}`
	const second = `{"source_folder_label":"Archive","destination_folder_id":"family"}`
	for _, rows := range []string{first, first + "," + first, first + "," + second + "," + `{"source_folder_label":"Unknown","destination_folder_id":"other"}`} {
		writeMappings(t, mapping, rows)
		if _, err := client.run(t, "data-import-preview", ids, flags); err == nil {
			t.Fatalf("accepted invalid mappings %s", rows)
		}
	}
	writeMappings(t, mapping, second+","+first)
	if _, err := client.run(t, "data-import-preview", ids, flags); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(receipt)
	if err != nil || !strings.Contains(string(body), `"private":true`) || !strings.Contains(string(body), `"reference_count":2`) {
		t.Fatalf("missing observations: %s (%v)", body, err)
	}
}

func writeMappings(t *testing.T, path, rows string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(`{"version":1,"mappings":[`+rows+`]}`), 0600); err != nil {
		t.Fatal(err)
	}
}

// A second apply only links a pre-existing original. Imported originals and
// destination conflicts are terminal checkpoints and require no more bytes.
func TestPortableResumeUsesExistingCheckpoints(t *testing.T) {
	dir := t.TempDir()
	var inventory strings.Builder
	states := []string{"already_present", "imported", "destination_conflict"}
	for i := range states {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(states[i])))
		a := dataPackageAsset{AssetKey: "sha256:" + hash, SHA256: hash, SizeBytes: 25, MediaKind: "image", Format: "png", LifecycleState: "active", ImportedAt: time.Now().UTC(), Metadata: json.RawMessage("{}")}
		if err := json.NewEncoder(&inventory).Encode(a); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "assets.jsonl"), []byte(inventory.String()), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const path = "/data-import-runs/prior/assets"
	var linked atomic.Int32
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(states[0])))
	server := cliapptest.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case path:
			var req dataImportApplyAssetBatch
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Items) != len(states) {
				t.Errorf("unexpected batch length %d: %v", len(req.Items), err)
				return
			}
			response := dataImportApplyAssetResponse{}
			for i, item := range req.Items {
				response.Items = append(response.Items, dataImportApplyAssetState{dataImportApplyAssetManifestItem: item, State: states[i]})
			}
			json.NewEncoder(w).Encode(response)
		case path + "/1/link":
			linked.Add(1)
			fmt.Fprintf(w, `{"item":{"asset_sequence":1,"asset_key":"sha256:%s","state":"already_present","destination_asset_id":"existing"}}`, hash)
		default:
			t.Errorf("unexpected extra request: %s", r.URL)
		}
	}))
	p := packageTransfer{root: root, manifest: dataPackageManifest{AssetsFile: "assets.jsonl", AssetCount: 3}, reportPath: filepath.Join(t.TempDir(), "receipt.jsonl"), url: server.URL, client: server.Client()}
	report, err := p.report()
	if err != nil {
		t.Fatal(err)
	}
	defer report.file.Close()
	if err = p.applyOriginals(dataImportApplyLease{Run: dataImportApplyRun{ID: "prior"}, LeaseToken: "lease"}, report); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(p.reportPath)
	if err != nil || linked.Load() != 1 || !strings.Contains(string(body), `"destination_asset_id":"existing"`) {
		t.Fatalf("links=%d report=%s err=%v", linked.Load(), body, err)
	}
	for _, state := range states {
		if !strings.Contains(string(body), state) {
			t.Errorf("missing checkpoint %s in %s", state, body)
		}
	}
}
