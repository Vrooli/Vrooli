package library

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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

type exportDownloadRecord struct {
	AssetKey string          `json:"asset_key"`
	Kind     string          `json:"kind"`
	Payload  json.RawMessage `json:"payload"`
}

type exportDownloadItem struct {
	AssetID        string          `json:"asset_id"`
	ExpectedSHA256 string          `json:"sha256"`
	SizeBytes      int64           `json:"size_bytes"`
	MediaKind      string          `json:"media_kind"`
	MediaType      string          `json:"media_type"`
	Format         string          `json:"format"`
	Width          int             `json:"width"`
	Height         int             `json:"height"`
	Orientation    int             `json:"orientation"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
	CaptureTimeUTC string          `json:"capture_time_utc,omitempty"`
	ImportedAt     time.Time       `json:"imported_at"`
	RelativePath   string          `json:"relative_path"`
	LifecycleState string          `json:"lifecycle_state"`
}

type exportDownloadPage struct {
	Items      []exportDownloadItem `json:"items"`
	NextCursor string               `json:"next_cursor"`
}

type exportDownloadMarker struct {
	Version   int       `json:"version"`
	LibraryID string    `json:"library_id"`
	RunID     string    `json:"run_id"`
	Verified  int       `json:"verified_assets"`
	UpdatedAt time.Time `json:"updated_at"`
	Status    string    `json:"status"`
}

type photoExportHTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

func (h *handlers) dataExportDownload(ctx cliapp.RunContext) error {
	libraryID, runID := ctx.Positional("library-id"), ctx.Positional("run-id")
	out := strings.TrimSpace(ctx.Flag("out"))
	if out == "" {
		return fmt.Errorf("--out is required")
	}
	resume := false
	if raw := strings.TrimSpace(ctx.Flag("resume")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("--resume must be true or false")
		}
		resume = parsed
	}
	if resume {
		info, err := os.Stat(out)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("--resume requires an existing incomplete export directory")
		}
		var marker exportDownloadMarker
		data, err := os.ReadFile(filepath.Join(out, ".incomplete.json"))
		if err != nil || json.Unmarshal(data, &marker) != nil || marker.Version != 1 || marker.LibraryID != libraryID || marker.RunID != runID || marker.Status != "incomplete" {
			return fmt.Errorf("--resume requires a matching incomplete export directory")
		}
	}
	client, origin := cliapp.NewConnectHTTPClient(h.core)
	base := strings.TrimRight(origin, "/")
	collection := base + photoDataExportEndpoint(libraryID)
	var runResponse struct {
		Run exportDownloadRun `json:"run"`
	}
	if err := photoExportJSONRequest(client, collection+"/"+url.PathEscape(runID), &runResponse); err != nil {
		return fmt.Errorf("read export snapshot: %w", err)
	}
	if runResponse.Run.ID != runID || runResponse.Run.LibraryID != libraryID || runResponse.Run.Status != "snapshot_ready" {
		return fmt.Errorf("export snapshot identity or status is invalid")
	}
	if runResponse.Run.CatalogSnapshotVersion != 1 {
		return fmt.Errorf("export snapshot predates catalog relationship snapshots; create a new snapshot")
	}
	if !resume {
		if err := os.Mkdir(out, 0o700); err != nil {
			return fmt.Errorf("create export directory (existing directories are not overwritten): %w", err)
		}
	}
	for _, name := range []string{"photos", "metadata"} {
		if err := os.MkdirAll(filepath.Join(out, name), 0o700); err != nil {
			return fmt.Errorf("create export directory: %w", err)
		}
	}
	marker := exportDownloadMarker{Version: 1, LibraryID: libraryID, RunID: runID, Status: "incomplete", UpdatedAt: time.Now().UTC()}
	if err := writePhotoExportJSON(filepath.Join(out, ".incomplete.json"), marker); err != nil {
		return err
	}
	marker.Verified = 0 // Resume re-verifies every item in the durable inventory.
	finished := false
	defer func() {
		if finished {
			_ = os.Remove(filepath.Join(out, ".incomplete.json"))
		}
	}()

	configPath := filepath.Join(out, "collection-configuration.json")
	if err := downloadPhotoExportConfiguration(client, collection, runID, configPath); err != nil {
		return err
	}
	assetsTemp := filepath.Join(out, ".assets.jsonl.partial")
	assetsFile, err := os.OpenFile(assetsTemp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create asset manifest: %w", err)
	}
	writer := bufio.NewWriter(assetsFile)
	cursor := ""
	for {
		query := url.Values{"limit": {"200"}}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		var page exportDownloadPage
		endpoint := collection + "/" + url.PathEscape(runID) + "/items?" + query.Encode()
		if err := photoExportJSONRequest(client, endpoint, &page); err != nil {
			_ = assetsFile.Close()
			return fmt.Errorf("read export inventory page: %w", err)
		}
		for _, item := range page.Items {
			if !validPhotoExportAssetID(item.AssetID) || item.SizeBytes <= 0 || item.SizeBytes > 64<<20 || len(item.ExpectedSHA256) != sha256.Size*2 {
				_ = assetsFile.Close()
				return fmt.Errorf("export inventory contains an invalid asset record")
			}
			if _, err := hex.DecodeString(item.ExpectedSHA256); err != nil {
				_ = assetsFile.Close()
				return fmt.Errorf("export inventory contains an invalid SHA-256")
			}
			portableAsset := portableExportAsset(item)
			if err := writePhotoExportJSON(filepath.Join(out, "metadata", strings.ToLower(item.ExpectedSHA256)+".json"), portableAsset); err != nil {
				_ = assetsFile.Close()
				return err
			}
			photoPath := filepath.Join(out, "photos", strings.ToLower(item.ExpectedSHA256)+"."+photoExportExtension(item.Format))
			valid, err := photoExportFileMatches(photoPath, item.SizeBytes, item.ExpectedSHA256)
			if err != nil {
				_ = assetsFile.Close()
				return fmt.Errorf("verify asset %s: %w", item.AssetID, err)
			}
			if !valid {
				originalURL := collection + "/" + url.PathEscape(runID) + "/items/" + url.PathEscape(item.AssetID) + "/original"
				if err := downloadPhotoExportOriginal(client, originalURL, photoPath, item); err != nil {
					_ = assetsFile.Close()
					return fmt.Errorf("download asset %s: %w", item.AssetID, err)
				}
			}
			encoded, err := json.Marshal(portableAsset)
			if err != nil {
				_ = assetsFile.Close()
				return err
			}
			if _, err := writer.Write(append(encoded, '\n')); err != nil {
				_ = assetsFile.Close()
				return fmt.Errorf("write asset manifest: %w", err)
			}
			marker.Verified++
		}
		// Persist progress once per bounded page. Resume re-verifies local files,
		// so an interrupted page does not need a per-photo journal write.
		marker.UpdatedAt = time.Now().UTC()
		if err := writePhotoExportJSON(filepath.Join(out, ".incomplete.json"), marker); err != nil {
			_ = assetsFile.Close()
			return err
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if err := writer.Flush(); err != nil {
		_ = assetsFile.Close()
		return err
	}
	if err := assetsFile.Sync(); err != nil {
		_ = assetsFile.Close()
		return err
	}
	if err := assetsFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(assetsTemp, filepath.Join(out, "assets.jsonl")); err != nil {
		return fmt.Errorf("finalize asset manifest: %w", err)
	}
	if marker.Verified != runResponse.Run.Total {
		return fmt.Errorf("verified %d originals but snapshot contains %d assets", marker.Verified, runResponse.Run.Total)
	}
	recordCount, err := downloadPhotoExportRecords(client, collection, runID, filepath.Join(out, "catalog-records.jsonl"))
	if err != nil {
		return err
	}
	if recordCount != runResponse.Run.RecordCount {
		return fmt.Errorf("downloaded %d catalog records but snapshot contains %d", recordCount, runResponse.Run.RecordCount)
	}
	manifest := map[string]any{
		"format": "image-tools-photo-data-export", "format_version": 2,
		"run_id": runID, "library_id": libraryID,
		"library_name": runResponse.Run.LibraryName, "timezone": runResponse.Run.Timezone,
		"created_at": runResponse.Run.CreatedAt, "asset_count": marker.Verified,
		"assets_file": "assets.jsonl", "catalog_record_count": recordCount,
		"catalog_records_file": "catalog-records.jsonl", "configuration_file": "collection-configuration.json",
		"catalog_consistency": "sqlite_snapshot_at_run_creation",
		"status":              "catalog_snapshot_verified", "package_complete": true,
		"contents_note": "Original bytes were verified against the run digest; metadata, relationships, and configuration reflect one SQLite snapshot at run creation. This is not a scenario database backup or restore package. Folder labels, relative paths, tag labels, and review notes may contain personal information.",
	}
	if err := writePhotoExportJSON(filepath.Join(out, "manifest.json"), manifest); err != nil {
		return err
	}
	finished = true
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Downloaded and verified %d originals and %d catalog records to %s", marker.Verified, recordCount, out)}})
}

func portableExportAsset(item exportDownloadItem) map[string]any {
	return map[string]any{
		"asset_key": "sha256:" + strings.ToLower(item.ExpectedSHA256),
		"sha256":    item.ExpectedSHA256, "size_bytes": item.SizeBytes,
		"media_kind": item.MediaKind, "media_type": item.MediaType, "format": item.Format,
		"width": item.Width, "height": item.Height, "orientation": item.Orientation,
		"metadata": item.Metadata, "capture_time_utc": item.CaptureTimeUTC,
		"imported_at": item.ImportedAt, "relative_path": item.RelativePath,
		"lifecycle_state": item.LifecycleState,
	}
}

func photoExportJSONRequest(client photoExportHTTPDoer, endpoint string, target any) error {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("request failed (%d): %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 16<<20)).Decode(target); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func downloadPhotoExportConfiguration(client photoExportHTTPDoer, collectionURL, runID, out string) error {
	endpoint := strings.TrimRight(collectionURL, "/") + "/" + url.PathEscape(runID) + "/configuration"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request configuration export: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("configuration export failed (%d): %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 8<<20 || !json.Valid(data) {
		return fmt.Errorf("configuration response is invalid or exceeds 8 MiB")
	}
	return writePhotoExportBytes(out, data)
}

func downloadPhotoExportRecords(client photoExportHTTPDoer, collectionURL, runID, out string) (int, error) {
	tmp := out + ".partial"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, fmt.Errorf("create catalog record file: %w", err)
	}
	writer := bufio.NewWriter(file)
	count := 0
	cleanup := func(cause error) (int, error) {
		_ = file.Close()
		_ = os.Remove(tmp)
		return 0, cause
	}
	cursor := ""
	for {
		query := url.Values{"limit": {"200"}}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		endpoint := strings.TrimRight(collectionURL, "/") + "/" + url.PathEscape(runID) + "/records?" + query.Encode()
		var page struct {
			Records []exportDownloadRecord `json:"records"`
			Next    string                 `json:"next_cursor"`
		}
		if err := photoExportJSONRequest(client, endpoint, &page); err != nil {
			return cleanup(fmt.Errorf("read catalog records: %w", err))
		}
		for _, record := range page.Records {
			if !strings.HasPrefix(record.AssetKey, "sha256:") || len(record.AssetKey) != len("sha256:")+sha256.Size*2 || record.Kind == "" || !json.Valid(record.Payload) {
				return cleanup(fmt.Errorf("catalog snapshot contains an invalid relationship record"))
			}
			if _, err := hex.DecodeString(strings.TrimPrefix(record.AssetKey, "sha256:")); err != nil {
				return cleanup(fmt.Errorf("catalog snapshot contains an invalid asset key"))
			}
			encoded, err := json.Marshal(record)
			if err != nil {
				return cleanup(err)
			}
			if _, err := writer.Write(append(encoded, '\n')); err != nil {
				return cleanup(fmt.Errorf("write catalog records: %w", err))
			}
			count++
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	if err := writer.Flush(); err != nil {
		return cleanup(err)
	}
	if err := file.Sync(); err != nil {
		return cleanup(err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	if err := os.Rename(tmp, out); err != nil {
		_ = os.Remove(tmp)
		return 0, fmt.Errorf("finalize catalog records: %w", err)
	}
	return count, nil
}

func downloadPhotoExportOriginal(client photoExportHTTPDoer, endpoint, out string, item exportDownloadItem) error {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("original transfer failed (%d): %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, item.SizeBytes+1))
	if err != nil || int64(len(data)) != item.SizeBytes {
		return fmt.Errorf("downloaded byte count does not match snapshot")
	}
	digest := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), item.ExpectedSHA256) {
		return fmt.Errorf("downloaded SHA-256 does not match snapshot")
	}
	tmp := out + ".partial"
	if err := writePhotoExportBytes(tmp, data); err != nil {
		return err
	}
	if err := os.Rename(tmp, out); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func photoExportFileMatches(name string, expectedBytes int64, expectedSHA256 string) (bool, error) {
	file, err := os.Open(name)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() != expectedBytes {
		return false, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false, err
	}
	return strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expectedSHA256), nil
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

func writePhotoExportJSON(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writePhotoExportBytes(name, data)
}

func writePhotoExportBytes(name string, data []byte) error {
	tmp := name + ".tmp"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create export file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
