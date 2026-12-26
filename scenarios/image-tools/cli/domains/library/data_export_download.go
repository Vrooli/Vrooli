package library

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

type exportDownloadRun struct {
	ID                     string    `json:"id"`
	LibraryID              string    `json:"library_id"`
	FormatVersion          int       `json:"format_version"`
	CatalogSnapshotVersion int       `json:"catalog_snapshot_version"`
	RecordCount            int       `json:"record_count"`
	Status                 string    `json:"status"`
	LibraryName            string    `json:"library_name"`
	Timezone               string    `json:"timezone"`
	Total                  int       `json:"total_count"`
	CreatedAt              time.Time `json:"created_at"`
}

type exportDownloadMarker struct {
	Version   int       `json:"version"`
	LibraryID string    `json:"library_id"`
	RunID     string    `json:"run_id"`
	Verified  int       `json:"verified_assets"`
	UpdatedAt time.Time `json:"updated_at"`
	Status    string    `json:"status"`
}

type packageDownload struct {
	root   *os.Root
	client transferClient
	url    string
	marker exportDownloadMarker
}

const incompleteExport = ".incomplete.json"

func (h *handlers) dataExportDownload(ctx cliapp.RunContext) error {
	library, id := ctx.Positional("library-id"), ctx.Positional("run-id")
	out := strings.TrimSpace(ctx.Flag("out"))
	if out == "" {
		return fmt.Errorf("--out is required")
	}
	var resume bool
	if raw := strings.TrimSpace(ctx.Flag("resume")); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("--resume must be true or false")
		}
		resume = value
	}
	client, origin := cliapp.NewConnectHTTPClient(h.core)
	endpoint := strings.TrimRight(origin, "/") + photoDataExportEndpoint(library) + "/" + url.PathEscape(id)
	var snapshot struct {
		Run exportDownloadRun `json:"run"`
	}
	if err := dataImportApplyJSON(client, http.MethodGet, endpoint, nil, &snapshot); err != nil {
		return fmt.Errorf("read export snapshot: %w", err)
	}
	run := snapshot.Run
	if run.ID != id || run.LibraryID != library || run.Status != "snapshot_ready" || run.CatalogSnapshotVersion != 1 {
		return fmt.Errorf("expected a ready snapshot with catalog relationships for the selected library")
	}
	if !resume {
		if err := os.Mkdir(out, 0700); err != nil {
			return fmt.Errorf("create new export directory: %w", err)
		}
	}
	dir, err := os.OpenRoot(out)
	if err != nil {
		return err
	}
	defer dir.Close()
	d := packageDownload{root: dir, client: client, url: endpoint, marker: exportDownloadMarker{Version: 1, RunID: id, LibraryID: library, Status: "incomplete"}}
	if err = d.download(run, resume); err != nil {
		return err
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Downloaded and verified %d originals and %d catalog records to %s", run.Total, run.RecordCount, out)}})
}

func (d *packageDownload) download(run exportDownloadRun, resume bool) error {
	if resume {
		if err := d.resume(run); err != nil {
			return err
		}
	}
	if err := d.checkpoint(); err != nil {
		return err
	}
	for _, name := range []string{"photos", "metadata"} {
		if err := d.root.Mkdir(name, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		if info, err := d.root.Lstat(name); err != nil || !info.IsDir() {
			return fmt.Errorf("%s must be a directory inside the package", name)
		}
	}
	if err := d.configuration(); err != nil {
		return err
	}
	if err := d.inventory("assets.jsonl", "items", run.Total); err != nil {
		return err
	}
	if err := d.inventory("catalog-records.jsonl", "records", run.RecordCount); err != nil {
		return err
	}
	manifest := map[string]any{
		"format": "image-tools-photo-data-export", "format_version": 2, "run_id": run.ID, "library_id": run.LibraryID,
		"library_name": run.LibraryName, "timezone": run.Timezone, "created_at": run.CreatedAt,
		"asset_count": run.Total, "assets_file": "assets.jsonl", "catalog_record_count": run.RecordCount,
		"catalog_records_file": "catalog-records.jsonl", "configuration_file": "collection-configuration.json",
		"catalog_consistency": "sqlite_snapshot_at_run_creation", "status": "catalog_snapshot_verified", "package_complete": true,
		"contents_note": "Original sizes and SHA-256 hashes match this snapshot. Folder labels, relative paths, tag labels and notes may contain personal information. Use the library backup to move an entire installation.",
	}
	if err := d.writeJSON("manifest.json", manifest); err != nil {
		return err
	}
	return d.root.Remove(incompleteExport)
}

func (d *packageDownload) checkpoint() error {
	d.marker.UpdatedAt = time.Now().UTC()
	return d.writeJSON(incompleteExport, d.marker)
}

func (d *packageDownload) configuration() error {
	response, err := d.get(d.url + "/configuration")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if err != nil || len(data) > 8<<20 || !json.Valid(data) {
		return fmt.Errorf("invalid configuration or response over 8 MiB")
	}
	return d.write("collection-configuration.json", func(w io.Writer) error { _, err := w.Write(data); return err })
}

type exportDownloadItem struct {
	AssetID string `json:"asset_id"`
	dataPackageAsset
}
type exportDownloadPage struct {
	Items      []exportDownloadItem `json:"items"`
	Records    []dataPackageRecord  `json:"records"`
	NextCursor string               `json:"next_cursor"`
}

// Both manifests come from the same snapshot. Only validated, complete files
// are renamed into place. Resume rechecks every local original by content.
func (d *packageDownload) inventory(name, kind string, want int) error {
	return d.write(name, func(w io.Writer) error {
		writer := bufio.NewWriter(w)
		encoder := json.NewEncoder(writer)
		cursor, count := "", 0
		for {
			query := url.Values{"limit": {"200"}}
			if cursor != "" {
				query.Set("cursor", cursor)
			}
			var page exportDownloadPage
			if err := d.readJSON(d.url+"/"+kind+"?"+query.Encode(), &page); err != nil {
				return err
			}
			n, err := d.page(encoder, kind, page)
			if err != nil {
				return err
			}
			count += n
			if page.NextCursor == "" {
				break
			}
			if count >= want || n == 0 || page.NextCursor == cursor {
				return fmt.Errorf("inconsistent %s page at entry %d", kind, count)
			}
			cursor = page.NextCursor
		}
		if count != want {
			return fmt.Errorf("verified %d %s but the snapshot contains %d", count, kind, want)
		}
		return writer.Flush()
	})
}

func (d *packageDownload) page(out *json.Encoder, kind string, page exportDownloadPage) (int, error) {
	if kind == "records" {
		for _, record := range page.Records {
			if !record.valid() {
				return 0, fmt.Errorf("invalid relationship in snapshot")
			}
			if err := out.Encode(record); err != nil {
				return 0, err
			}
		}
		return len(page.Records), nil
	}
	for _, item := range page.Items {
		if err := d.original(out, item); err != nil {
			return 0, fmt.Errorf("asset %s: %w", item.AssetID, err)
		}
		d.marker.Verified++
	}
	return len(page.Items), d.checkpoint()
}

func (d *packageDownload) original(out *json.Encoder, item exportDownloadItem) error {
	a := item.dataPackageAsset
	a.AssetKey = "sha256:" + a.SHA256
	if !validPhotoExportAssetID(item.AssetID) || !a.valid() {
		return fmt.Errorf("invalid snapshot asset")
	}
	if a.LifecycleState == "trashed" {
		a.LifecycleState = "trash"
	}
	status, err := verifyPackageOriginal(d.root, a)
	if err != nil {
		return err
	}
	if status != "verified" {
		if err := d.downloadOriginal(item.AssetID, a); err != nil {
			return err
		}
	}
	if err := d.writeJSON("metadata/"+a.SHA256+".json", a); err != nil {
		return err
	}
	return out.Encode(a)
}

func (d *packageDownload) downloadOriginal(id string, a dataPackageAsset) error {
	response, err := d.get(d.url + "/items/" + url.PathEscape(id) + "/original")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return d.write(a.filename(), func(w io.Writer) error {
		hash := sha256.New()
		n, err := io.Copy(io.MultiWriter(w, hash), io.LimitReader(response.Body, a.SizeBytes+1))
		if err != nil {
			return err
		}
		if n != a.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != a.SHA256 {
			return fmt.Errorf("downloaded size or digest does not match the snapshot")
		}
		return nil
	})
}

func (d *packageDownload) get(endpoint string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	response, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	if err = checkTransferStatus(response); err != nil {
		response.Body.Close()
		return nil, err
	}
	return response, nil
}
func (d *packageDownload) readJSON(endpoint string, dest any) error {
	return transferJSON(context.Background(), d.client, http.MethodGet, endpoint, nil, dest, 16<<20)
}

func (d *packageDownload) writeJSON(name string, value any) error {
	return d.write(name, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(value)
	})
}

// Never truncate a predictable temporary path in a resumed package.
func (d *packageDownload) write(name string, save func(io.Writer) error) error {
	tmp := ".transfer-" + rand.Text()
	file, err := d.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer d.root.Remove(tmp)
	defer file.Close()
	if err = save(file); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return d.root.Rename(tmp, name)
}

func photoExportExtension(format string) string {
	format = strings.ToLower(strings.TrimPrefix(format, "."))
	if format == "" || len(format) > 12 {
		return "bin"
	}
	for _, char := range format {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return "bin"
		}
	}
	return format
}

func validPhotoExportAssetID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, char := range value {
		switch i {
		case 8, 13, 18, 23:
			if char != '-' {
				return false
			}
		default:
			if (char < '0' || char > '9') && (char < 'a' || char > 'f') && (char < 'A' || char > 'F') {
				return false
			}
		}
	}
	return true
}

func (d *packageDownload) resume(run exportDownloadRun) error {
	var prior exportDownloadMarker
	info, err := d.root.Lstat(incompleteExport)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return fmt.Errorf("--resume requires an incomplete export directory")
	}
	raw, err := d.root.ReadFile(incompleteExport)
	if err != nil || json.Unmarshal(raw, &prior) != nil || prior.Version != 1 || prior.LibraryID != run.LibraryID || prior.RunID != run.ID || prior.Status != "incomplete" {
		return fmt.Errorf("--resume requires the same collection and export snapshot")
	}
	return nil
}
