package library

import (
	"bytes"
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
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
)

type handlers struct {
	core *cliapp.ScenarioApp
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries", nil)
}

func (h *handlers) audit(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"limit", "cursor"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/audit-events"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) create(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost, "/api/v1/library/libraries", map[string]string{
		"name": ctx.Flag("name"), "timezone": ctx.Flag("timezone"),
	})
}

func (h *handlers) updateLibrary(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPut,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id")),
		map[string]string{"name": ctx.Flag("name"), "timezone": ctx.Flag("timezone"), "default_metadata_policy": ctx.Flag("default-metadata-policy")})
}

func (h *handlers) folders(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/folders"
	if state := ctx.Flag("state"); state != "" {
		endpoint += "?state=" + url.QueryEscape(state)
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) folderCreate(ctx cliapp.RunContext) error {
	settings, err := parseJSONFlag(ctx.Flag("settings"))
	if err != nil {
		return fmt.Errorf("--settings: %w", err)
	}
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/folders",
		map[string]any{"label": ctx.Flag("label"), "settings": settings})
}

func (h *handlers) folderUpdate(ctx cliapp.RunContext) error {
	settings, err := parseJSONFlag(ctx.Flag("settings"))
	if err != nil {
		return fmt.Errorf("--settings: %w", err)
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/folders/" + url.PathEscape(ctx.Positional("folder-id"))
	return h.request(ctx, http.MethodPut, endpoint, map[string]any{"label": ctx.Flag("label"), "settings": settings})
}

func (h *handlers) folderArchive(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/folders/"+url.PathEscape(ctx.Positional("folder-id")), nil)
}

func (h *handlers) folderRestore(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/folders/"+url.PathEscape(ctx.Positional("folder-id"))+"/restore", nil)
}

func (h *handlers) folderLocations(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"cursor", "limit"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/folders/" + url.PathEscape(ctx.Positional("folder-id")) + "/locations"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

// folderRelink fingerprints only the explicitly selected destination file.
// The absolute source directory stays on the CLI host; the request carries
// only normalized relative paths and metadata, never image bytes.
func (h *handlers) folderRelink(ctx cliapp.RunContext) error {
	fromPath, err := cleanFolderRelinkPath(ctx.Positional("from-relative-path"))
	if err != nil {
		return fmt.Errorf("from-relative-path: %w", err)
	}
	toPath, err := cleanFolderRelinkPath(ctx.Positional("to-relative-path"))
	if err != nil {
		return fmt.Errorf("to-relative-path: %w", err)
	}
	sourceDir := strings.TrimSpace(ctx.Positional("source-dir"))
	if sourceDir == "" {
		return fmt.Errorf("source-dir is required")
	}
	absSourceDir, err := filepath.Abs(sourceDir)
	if err != nil {
		return fmt.Errorf("resolve source directory: %w", err)
	}
	root, err := os.OpenRoot(absSourceDir)
	if err != nil {
		return fmt.Errorf("open source directory: %w", err)
	}
	defer root.Close()

	file, err := root.Open(filepath.FromSlash(toPath))
	if err != nil {
		return fmt.Errorf("open destination relative path %q: %w", toPath, err)
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return fmt.Errorf("inspect destination relative path %q: %w", toPath, err)
	}
	if !before.Mode().IsRegular() {
		return fmt.Errorf("destination relative path %q must be a regular file", toPath)
	}
	if before.Size() > maxFolderImportFileBytes {
		return fmt.Errorf("destination file exceeds the %d MiB photo import limit", maxFolderImportFileBytes>>20)
	}
	digest := sha256.New()
	hashed, err := io.Copy(digest, io.LimitReader(file, maxFolderImportFileBytes+1))
	if err != nil {
		return fmt.Errorf("hash destination relative path %q: %w", toPath, err)
	}
	if hashed > maxFolderImportFileBytes {
		return fmt.Errorf("destination file grew beyond the %d MiB photo import limit while fingerprinting", maxFolderImportFileBytes>>20)
	}
	after, err := file.Stat()
	if err != nil {
		return fmt.Errorf("reinspect destination relative path %q: %w", toPath, err)
	}
	if !after.Mode().IsRegular() || after.Size() != before.Size() || hashed != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return fmt.Errorf("destination file changed while it was being fingerprinted: %s", toPath)
	}

	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/folders/" + url.PathEscape(ctx.Positional("folder-id")) + "/relink"
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{
		"from_relative_path": fromPath,
		"to_relative_path":   toPath,
		"sha256":             hex.EncodeToString(digest.Sum(nil)),
		"size_bytes":         after.Size(),
		"source_modified_at": after.ModTime().UTC().Format(time.RFC3339Nano),
	})
}

func cleanFolderRelinkPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" || strings.Contains(raw, "\\") || path.IsAbs(raw) {
		return "", fmt.Errorf("must be a non-empty slash-separated relative path")
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("must stay within the selected source directory")
	}
	return cleaned, nil
}

func (h *handlers) assets(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, pair := range [][2]string{{"q", "q"}, {"cursor", "cursor"}, {"limit", "limit"}, {"sort", "sort"}, {"state", "state"}, {"favorite", "favorite"}, {"review-state", "review_state"}, {"min-rating", "min_rating"}, {"min-width", "min_width"}, {"max-width", "max_width"}, {"min-height", "min_height"}, {"max-height", "max_height"}, {"format", "format"}, {"media-type", "media_type"}, {"orientation-state", "orientation_state"}} {
		if value := ctx.Flag(pair[0]); value != "" {
			values.Set(pair[1], value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) export(ctx cliapp.RunContext) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	outPath := strings.TrimSpace(ctx.Flag("out"))
	if outPath == "" {
		return fmt.Errorf("--out is required for the exported archive")
	}
	client, baseURL := cliapp.NewConnectHTTPClient(h.core)
	encoded, err := json.Marshal(map[string]any{"asset_ids": assetIDs})
	if err != nil {
		return fmt.Errorf("encode photo export request: %w", err)
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/export"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, strings.TrimRight(baseURL, "/")+endpoint, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("build photo export request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request photo export: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("photo export failed (%d): %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	file, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create export path %q (existing files are not overwritten): %w", outPath, err)
	}
	removePartial := true
	defer func() {
		_ = file.Close()
		if removePartial {
			_ = os.Remove(outPath)
		}
	}()
	const maxArchiveBytes = 160 << 20
	written, err := io.Copy(file, io.LimitReader(response.Body, maxArchiveBytes+1))
	if err != nil {
		return fmt.Errorf("write photo export: %w", err)
	}
	if written > maxArchiveBytes {
		return fmt.Errorf("photo export exceeds the 160 MiB archive limit")
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync photo export: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close photo export: %w", err)
	}
	removePartial = false
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Exported %d photos to %s (%d bytes)", len(assetIDs), outPath, written)}})
}

func (h *handlers) configurationExport(ctx cliapp.RunContext) error {
	outPath := strings.TrimSpace(ctx.Flag("out"))
	if outPath == "" {
		return fmt.Errorf("--out is required for the configuration export")
	}
	client, baseURL := cliapp.NewConnectHTTPClient(h.core)
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/configuration/export"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, strings.TrimRight(baseURL, "/")+endpoint, nil)
	if err != nil {
		return fmt.Errorf("build configuration export request: %w", err)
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
	file, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create configuration path %q (existing files are not overwritten): %w", outPath, err)
	}
	removePartial := true
	defer func() {
		_ = file.Close()
		if removePartial {
			_ = os.Remove(outPath)
		}
	}()
	const maxConfigurationBytes = 8 << 20
	written, err := io.Copy(file, io.LimitReader(response.Body, maxConfigurationBytes+1))
	if err != nil {
		return fmt.Errorf("write configuration export: %w", err)
	}
	if written > maxConfigurationBytes {
		return fmt.Errorf("configuration export exceeds the 8 MiB limit")
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync configuration export: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close configuration export: %w", err)
	}
	removePartial = false
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Exported collection configuration to %s (%d bytes)", outPath, written)}})
}

func (h *handlers) configurationImport(ctx cliapp.RunContext) error {
	configPath := strings.TrimSpace(ctx.Flag("config"))
	if configPath == "" {
		return fmt.Errorf("--config is required")
	}
	file, err := os.Open(configPath)
	if err != nil {
		return fmt.Errorf("open configuration file %q: %w", configPath, err)
	}
	defer file.Close()
	const maxConfigurationBytes = 8 << 20
	encoded, err := io.ReadAll(io.LimitReader(file, maxConfigurationBytes+1))
	if err != nil {
		return fmt.Errorf("read configuration file: %w", err)
	}
	if len(encoded) == 0 || len(encoded) > maxConfigurationBytes || !json.Valid(encoded) {
		return fmt.Errorf("--config must contain one valid JSON document no larger than 8 MiB")
	}
	applyDetectionPolicies := strings.TrimSpace(ctx.Flag("apply-detection-policies"))
	if applyDetectionPolicies != "" && !strings.EqualFold(applyDetectionPolicies, "true") && !strings.EqualFold(applyDetectionPolicies, "false") {
		return fmt.Errorf("--apply-detection-policies must be true or false")
	}
	payload := struct {
		Configuration          json.RawMessage `json:"configuration"`
		ApplyDetectionPolicies bool            `json:"apply_detection_policies"`
	}{Configuration: encoded, ApplyDetectionPolicies: strings.EqualFold(applyDetectionPolicies, "true")}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/configuration/import"
	return h.request(ctx, http.MethodPost, endpoint, payload)
}

func (h *handlers) trashBatch(ctx cliapp.RunContext) error {
	return h.setAssetsTrash(ctx, true)
}

func (h *handlers) restoreBatch(ctx cliapp.RunContext) error {
	return h.setAssetsTrash(ctx, false)
}

func (h *handlers) setAssetsTrash(ctx cliapp.RunContext, trashed bool) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	state := "restore"
	if trashed {
		state = "trash"
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/" + state + "/batch"
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{"asset_ids": assetIDs})
}

func (h *handlers) repairQueue(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"cursor", "limit"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/repair-queue"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) searches(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/saved-searches", nil)
}

func (h *handlers) searchCreate(ctx cliapp.RunContext) error {
	filters, err := parseJSONObjectFlag(ctx.Flag("review-filters"))
	if err != nil {
		return fmt.Errorf("--review-filters: %w", err)
	}
	structuralFilters, err := parseJSONObjectFlag(ctx.Flag("structural-filters"))
	if err != nil {
		return fmt.Errorf("--structural-filters: %w", err)
	}
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/saved-searches",
		map[string]any{
			"label": ctx.Flag("label"), "query": ctx.Flag("query"), "sort": ctx.Flag("sort"),
			"subject_id": ctx.Flag("subject-id"), "review_filters": filters, "structural_filters": structuralFilters,
		})
}

func (h *handlers) searchDelete(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/saved-searches/"+url.PathEscape(ctx.Positional("search-id")), nil)
}

func (h *handlers) albums(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/albums", nil)
}

func (h *handlers) albumCreate(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/albums",
		map[string]string{"label": ctx.Flag("label")})
}

func (h *handlers) albumDelete(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/albums/"+url.PathEscape(ctx.Positional("album-id")), nil)
}

func (h *handlers) albumAssets(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, pair := range [][2]string{{"q", "q"}, {"cursor", "cursor"}, {"limit", "limit"}, {"sort", "sort"}, {"state", "state"}, {"favorite", "favorite"}, {"review-state", "review_state"}, {"min-rating", "min_rating"}, {"min-width", "min_width"}, {"max-width", "max_width"}, {"min-height", "min_height"}, {"max-height", "max_height"}, {"format", "format"}, {"media-type", "media_type"}, {"orientation-state", "orientation_state"}} {
		if value := ctx.Flag(pair[0]); value != "" {
			values.Set(pair[1], value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/albums/" + url.PathEscape(ctx.Positional("album-id")) + "/assets"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) albumAdd(ctx cliapp.RunContext) error {
	return h.updateAlbumAssets(ctx, false)
}

func (h *handlers) albumRemove(ctx cliapp.RunContext) error {
	return h.updateAlbumAssets(ctx, true)
}

func (h *handlers) updateAlbumAssets(ctx cliapp.RunContext, remove bool) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	method := http.MethodPost
	if remove {
		method = http.MethodDelete
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/albums/" + url.PathEscape(ctx.Positional("album-id")) + "/assets"
	return h.request(ctx, method, endpoint, map[string]any{"asset_ids": assetIDs})
}

func (h *handlers) categories(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/suggestions"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) review(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/review"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) reviewSave(ctx cliapp.RunContext) error {
	rating, err := strconv.Atoi(ctx.Flag("rating"))
	if err != nil || rating < 0 || rating > 5 {
		return fmt.Errorf("--rating must be an integer from 0 to 5")
	}
	favorite, err := strconv.ParseBool(ctx.Flag("favorite"))
	if err != nil {
		return fmt.Errorf("--favorite must be true or false")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/review"
	return h.request(ctx, http.MethodPut, endpoint, map[string]any{
		"rating": rating, "favorite": favorite, "review_state": ctx.Flag("state"), "note": ctx.Flag("note"),
	})
}

func (h *handlers) reviewBatch(ctx cliapp.RunContext) error {
	rating, err := strconv.Atoi(ctx.Flag("rating"))
	if err != nil || rating < 0 || rating > 5 {
		return fmt.Errorf("--rating must be an integer from 0 to 5")
	}
	favorite, err := strconv.ParseBool(ctx.Flag("favorite"))
	if err != nil {
		return fmt.Errorf("--favorite must be true or false")
	}
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/review/batch"
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{
		"asset_ids": assetIDs, "rating": rating, "favorite": favorite,
		"review_state": ctx.Flag("state"), "note": ctx.Flag("note"),
	})
}

func splitUniqueAssetIDs(value string) []string {
	parts := strings.Split(value, ",")
	seen := make(map[string]struct{}, len(parts))
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			return nil
		}
		if _, ok := seen[id]; ok {
			return nil
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func (h *handlers) categoryReview(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/suggestions/" + url.PathEscape(ctx.Positional("suggestion-id"))
	return h.request(ctx, http.MethodPatch, endpoint, map[string]string{"review_state": ctx.Flag("state")})
}

func (h *handlers) categoryOverride(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/override"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) categoryOverrideSet(ctx cliapp.RunContext) error {
	value := strings.TrimSpace(ctx.Flag("categories"))
	categories := []string{}
	if value != "" {
		for _, category := range strings.Split(value, ",") {
			category = strings.TrimSpace(category)
			if category == "" {
				return fmt.Errorf("--categories must be comma-separated category names without empty entries")
			}
			categories = append(categories, category)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/override"
	return h.request(ctx, http.MethodPut, endpoint, map[string][]string{"categories": categories})
}

func (h *handlers) categoryOverrideClear(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/override"
	return h.request(ctx, http.MethodDelete, endpoint, nil)
}

func (h *handlers) categoryOverrideBatchSet(ctx cliapp.RunContext) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	value := strings.TrimSpace(ctx.Flag("categories"))
	categories := []string{}
	if value != "" {
		for _, category := range strings.Split(value, ",") {
			category = strings.TrimSpace(category)
			if category == "" {
				return fmt.Errorf("--categories must be comma-separated category names without empty entries")
			}
			categories = append(categories, category)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/categories/override/batch"
	return h.request(ctx, http.MethodPut, endpoint, map[string]any{"asset_ids": assetIDs, "categories": categories})
}

func (h *handlers) categoryOverrideBatchClear(ctx cliapp.RunContext) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/categories/override/batch-clear"
	return h.request(ctx, http.MethodPost, endpoint, map[string][]string{"asset_ids": assetIDs})
}

func (h *handlers) categorySuggest(ctx cliapp.RunContext) error {
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	return suggestCategories(context.Background(), client, baseURL, ctx.Positional("library-id"), ctx.Positional("asset-id"), ctx.Flag("operation-id"))
}

func (h *handlers) facePolicy(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/face-policy", nil)
}

func (h *handlers) facePolicySet(ctx cliapp.RunContext) error {
	enabled, err := strconv.ParseBool(ctx.Flag("enabled"))
	if err != nil {
		return fmt.Errorf("--enabled must be true or false")
	}
	return h.request(ctx, http.MethodPut,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/face-policy",
		map[string]bool{"face_detection_enabled": enabled})
}

func (h *handlers) faceDetect(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces", nil)
}

func (h *handlers) faces(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces", nil)
}

func (h *handlers) faceAssign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPut, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces/"+url.PathEscape(ctx.Positional("face-id"))+"/subject",
		map[string]string{"subject_id": ctx.Positional("subject-id")})
}

func (h *handlers) faceUnassign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces/"+url.PathEscape(ctx.Positional("face-id"))+"/subject", nil)
}

func (h *handlers) petPolicy(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/pet-policy", nil)
}

func (h *handlers) petPolicySet(ctx cliapp.RunContext) error {
	enabled, err := strconv.ParseBool(ctx.Flag("enabled"))
	if err != nil {
		return fmt.Errorf("--enabled must be true or false")
	}
	return h.request(ctx, http.MethodPut,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/pet-policy",
		map[string]bool{"pet_detection_enabled": enabled})
}

func (h *handlers) petDetect(ctx cliapp.RunContext) error {
	operationID := ctx.Flag("operation-id")
	if operationID == "" {
		generated, err := newOperationID()
		if err != nil {
			return fmt.Errorf("generate pet detection operation ID: %w", err)
		}
		operationID = generated
	}
	libraryID := url.PathEscape(ctx.Positional("library-id"))
	assetID := url.PathEscape(ctx.Positional("asset-id"))
	basePath := "/api/v1/library/libraries/" + libraryID + "/assets/" + assetID + "/pets"
	data, err := h.requestBytes(http.MethodPost, basePath+"/jobs", map[string]string{"operation_id": operationID})
	if err != nil {
		return err
	}
	var submitted struct {
		JobID    string `json:"job_id"`
		ModelID  string `json:"model_id"`
		Revision int64  `json:"revision"`
	}
	if err := json.Unmarshal(data, &submitted); err != nil || submitted.JobID == "" || submitted.ModelID == "" || submitted.Revision <= 0 {
		return fmt.Errorf("pet detection endpoint returned an invalid job")
	}
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	jobClient := jobsconnect.NewJobsServiceClient(client, baseURL)
	terminal, err := jobClient.WaitJob(context.Background(), connect.NewRequest(&jobsv1.WaitJobRequest{Id: submitted.JobID}))
	if err != nil {
		return cliapp.WrapAPIError("wait for pet detection", err, nil)
	}
	job := terminal.Msg.GetJob()
	if job == nil || job.GetState() != jobsv1.JobState_JOB_STATE_SUCCEEDED || job.GetResultRef() == "" {
		if job == nil {
			return fmt.Errorf("pet detection job %s returned no job record", submitted.JobID)
		}
		return fmt.Errorf("pet detection job %s %s: %s", submitted.JobID, job.GetState().String(), job.GetError())
	}
	return h.request(ctx, http.MethodPost, basePath, map[string]any{
		"revision": submitted.Revision, "model_id": submitted.ModelID, "source_job_id": submitted.JobID,
	})
}

func (h *handlers) pets(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/pets", nil)
}

func (h *handlers) petAssign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPut, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/pets/"+url.PathEscape(ctx.Positional("detection-id"))+"/subject",
		map[string]string{"subject_id": ctx.Positional("subject-id")})
}

func (h *handlers) petUnassign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/pets/"+url.PathEscape(ctx.Positional("detection-id"))+"/subject", nil)
}

func (h *handlers) tags(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/tags"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) tagCatalog(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"q", "limit", "cursor"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/tags"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) tagsAdd(ctx cliapp.RunContext) error { return h.batchTag(ctx, "", http.MethodPost) }
func (h *handlers) tagsRemove(ctx cliapp.RunContext) error {
	return h.batchTag(ctx, "-remove", http.MethodPost)
}
func (h *handlers) tagsRestore(ctx cliapp.RunContext) error {
	return h.batchTag(ctx, "-restore", http.MethodPost)
}

func (h *handlers) tagsRemoveAll(ctx cliapp.RunContext) error {
	return h.collectionTagLifecycle(ctx, "remove-all")
}

func (h *handlers) tagsRestoreAll(ctx cliapp.RunContext) error {
	return h.collectionTagLifecycle(ctx, "restore-all")
}

func (h *handlers) collectionTagLifecycle(ctx cliapp.RunContext, action string) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/tags/"+action,
		map[string]string{"label": ctx.Flag("label")})
}

func (h *handlers) batchTag(ctx cliapp.RunContext, suffix, method string) error {
	assetIDs, err := parseIDList(ctx.Flag("asset-ids"))
	if err != nil {
		return fmt.Errorf("--asset-ids: %w", err)
	}
	return h.request(ctx, method,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/tags/batch"+suffix,
		map[string]any{"asset_ids": assetIDs, "label": ctx.Flag("label")})
}

func (h *handlers) tagsRename(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/tags/rename",
		map[string]string{"old_label": ctx.Flag("old-label"), "new_label": ctx.Flag("new-label")})
}

func (h *handlers) subjects(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/subjects", nil)
}

func (h *handlers) subjectCreate(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/subjects",
		map[string]string{"kind": ctx.Flag("kind"), "label": ctx.Flag("label")})
}

func (h *handlers) subjectMerge(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("source-subject-id")) + "/merge"
	return h.request(ctx, http.MethodPost, endpoint, map[string]string{"target_subject_id": ctx.Flag("target-subject-id")})
}

func (h *handlers) subjectSplit(ctx cliapp.RunContext) error {
	assetIDs, err := parseIDList(ctx.Flag("asset-ids"))
	if err != nil {
		return fmt.Errorf("--asset-ids: %w", err)
	}
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("source-subject-id")) + "/split"
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{"label": ctx.Flag("label"), "asset_ids": assetIDs})
}

func (h *handlers) subjectAssets(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, pair := range [][2]string{{"search", "search"}, {"cursor", "cursor"}, {"limit", "limit"}, {"sort", "sort"}, {"min-width", "min_width"}, {"max-width", "max_width"}, {"min-height", "min_height"}, {"max-height", "max_height"}, {"format", "format"}, {"media-type", "media_type"}, {"orientation-state", "orientation_state"}} {
		if value := ctx.Flag(pair[0]); value != "" {
			values.Set(pair[1], value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("subject-id")) + "/assets"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) subjectAssign(ctx cliapp.RunContext) error {
	return h.subjectAssignment(ctx, http.MethodPut)
}
func (h *handlers) subjectRemove(ctx cliapp.RunContext) error {
	return h.subjectAssignment(ctx, http.MethodDelete)
}

func (h *handlers) subjectAssignment(ctx cliapp.RunContext, method string) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/subjects/" + url.PathEscape(ctx.Positional("subject-id"))
	return h.request(ctx, method, endpoint, nil)
}

func (h *handlers) subjectBatchAssign(ctx cliapp.RunContext) error {
	return h.subjectBatch(ctx, "batch")
}
func (h *handlers) subjectBatchRemove(ctx cliapp.RunContext) error {
	return h.subjectBatch(ctx, "batch-remove")
}

func (h *handlers) subjectBatch(ctx cliapp.RunContext, action string) error {
	assetIDs, err := parseIDList(ctx.Flag("asset-ids"))
	if err != nil {
		return fmt.Errorf("--asset-ids: %w", err)
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("subject-id")) + "/assets/" + action
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{"asset_ids": assetIDs})
}

func (h *handlers) request(ctx cliapp.RunContext, method, path string, payload any) error {
	data, err := h.requestBytes(method, path, payload)
	if err != nil || len(data) == 0 {
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, data, "", "  "); err != nil {
		return fmt.Errorf("decode library response: %w", err)
	}
	_, err = fmt.Fprintln(ctx.Stdout(), pretty.String())
	return err
}

func (h *handlers) requestBytes(method, path string, payload any) ([]byte, error) {
	client, baseURL := cliapp.NewConnectHTTPClient(h.core)
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, strings.TrimRight(baseURL, "/")+path, body)
	if err != nil {
		return nil, fmt.Errorf("build library request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("library %s: %w", strings.ToLower(method), err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil {
		return nil, fmt.Errorf("read library response: %w", err)
	}
	if len(data) > 8<<20 {
		return nil, fmt.Errorf("library response exceeds 8 MiB")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("library request failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

func newOperationID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func parseJSONFlag(raw string) (any, error) {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, fmt.Errorf("expected a JSON object: %w", err)
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, fmt.Errorf("expected a JSON object")
	}
	return value, nil
}

func parseJSONObjectFlag(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(raw), &value); err != nil || value == nil {
		if err == nil {
			err = fmt.Errorf("expected a JSON object")
		}
		return nil, err
	}
	return value, nil
}

func parseIDList(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	ids := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			return nil, fmt.Errorf("provide comma-separated photo IDs")
		}
		if _, exists := seen[id]; exists {
			return nil, fmt.Errorf("duplicate photo ID %q", id)
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 || len(ids) > 200 {
		return nil, fmt.Errorf("provide between 1 and 200 photo IDs")
	}
	return ids, nil
}
