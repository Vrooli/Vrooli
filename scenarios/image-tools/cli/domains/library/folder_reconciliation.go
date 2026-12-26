package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
	"golang.org/x/text/unicode/norm"
)

const maxFolderReconciliationItems = 250000

type folderReconciliationScanItem struct {
	RelativePath     string    `json:"relative_path"`
	Disposition      string    `json:"disposition"`
	SizeBytes        int64     `json:"size_bytes"`
	SourceModifiedAt time.Time `json:"source_modified_at"`
	SHA256           string    `json:"sha256,omitempty"`
	OutcomeCode      string    `json:"outcome_code,omitempty"`
}

type folderReconciliationRun struct {
	ID                 string     `json:"id"`
	LibraryID          string     `json:"library_id"`
	SourceFolderID     string     `json:"source_folder_id"`
	SourceFolderLabel  string     `json:"source_folder_label"`
	Status             string     `json:"status"`
	FailureCode        string     `json:"failure_code,omitempty"`
	ExpectedItemCount  int        `json:"expected_item_count"`
	AddedCount         int        `json:"added_count"`
	ChangedCount       int        `json:"changed_count"`
	UnchangedCount     int        `json:"unchanged_count"`
	ExcludedCount      int        `json:"excluded_count"`
	UnsupportedCount   int        `json:"unsupported_count"`
	MissingCount       int        `json:"missing_count"`
	MoveCandidateCount int        `json:"move_candidate_count"`
	CreatedAt          time.Time  `json:"created_at"`
	CompletedAt        *time.Time `json:"completed_at,omitempty"`
	LeaseToken         string     `json:"lease_token,omitempty"`
}

// collectFolderImportManifest enumerates the whole explicit root once, building
// both import candidates and reconciliation observations from the same file
// metadata and fingerprint pass. It never descends through a symlink.
func collectFolderImportManifest(ctx context.Context, root *os.Root, settings folderImportSettings) ([]folderImportEntry, []folderReconciliationScanItem, error) {
	rootPath := root.Name()
	entries := make([]folderImportEntry, 0)
	items := make([]folderReconciliationScanItem, 0)
	err := filepath.WalkDir(rootPath, func(localPath string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("scan source directory: %w", walkErr)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if localPath == rootPath {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("source directory contains symlink %q; refusing an incomplete reconciliation", filepath.Base(localPath))
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(rootPath, localPath)
		if err != nil {
			return fmt.Errorf("resolve source-relative path: %w", err)
		}
		localRelative := filepath.ToSlash(relative)
		relative = norm.NFC.String(localRelative)
		stat, err := root.Stat(localRelative)
		if err != nil {
			return fmt.Errorf("inspect relative source file %q: %w", relative, err)
		}
		depth := strings.Count(relative, "/") + 1
		selected := (settings.Recursive || depth == 1) && (settings.MaxDepth <= 0 || depth <= settings.MaxDepth) &&
			matchesFolderImportPatterns(settings.IncludePatterns, relative, true) && !matchesFolderImportPatterns(settings.ExcludePatterns, relative, false)
		item := folderReconciliationScanItem{
			RelativePath: relative, SizeBytes: stat.Size(), SourceModifiedAt: stat.ModTime().UTC(),
		}
		if !stat.Mode().IsRegular() {
			item.Disposition = "unsupported"
			item.OutcomeCode = "unsupported_media"
		} else if !selected {
			item.Disposition = "excluded"
			item.OutcomeCode = "excluded_by_settings"
		} else if stat.Size() == 0 {
			item.Disposition = "unsupported"
			item.OutcomeCode = "empty_file"
		} else {
			file, openErr := root.Open(localRelative)
			if openErr != nil {
				return fmt.Errorf("open relative source file %q: %w", relative, openErr)
			}
			openedStat, statErr := file.Stat()
			if statErr != nil {
				_ = file.Close()
				return fmt.Errorf("inspect relative source file %q: %w", relative, statErr)
			}
			if !openedStat.Mode().IsRegular() || openedStat.Size() != stat.Size() || !openedStat.ModTime().Equal(stat.ModTime()) {
				_ = file.Close()
				return fmt.Errorf("source file changed during directory scan: %s", relative)
			}
			format, readErr := readFolderImportFormat(file)
			if readErr != nil {
				_ = file.Close()
				return fmt.Errorf("read relative source header %q: %w", relative, readErr)
			}
			if format == "" {
				item.Disposition = "unsupported"
				item.OutcomeCode = unsupportedFolderImportOutcome(relative)
			} else if len(settings.AcceptedFormats) > 0 && !folderImportFormatAccepted(format, settings.AcceptedFormats) {
				item.Disposition = "excluded"
				item.OutcomeCode = "excluded_by_settings"
			} else {
				item.Disposition = "importable"
				if stat.Size() > maxFolderImportFileBytes {
					item.Disposition = "unsupported"
					item.OutcomeCode = "too_large"
				} else {
					if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
						_ = file.Close()
						return fmt.Errorf("rewind relative source file %q: %w", relative, seekErr)
					}
					digest := sha256.New()
					if _, copyErr := io.Copy(digest, file); copyErr != nil {
						_ = file.Close()
						return fmt.Errorf("hash relative source file %q: %w", relative, copyErr)
					}
					item.SHA256 = hex.EncodeToString(digest.Sum(nil))
				}
			}
			if closeErr := file.Close(); closeErr != nil {
				return fmt.Errorf("close relative source file %q: %w", relative, closeErr)
			}
		}
		if !settings.PreserveHierarchy {
			item.RelativePath = flattenedFolderImportPath(item.RelativePath)
		}
		if err := validateFolderReconciliationPath(item.RelativePath); err != nil {
			return err
		}
		items = append(items, item)
		if len(items) > maxFolderReconciliationItems {
			return fmt.Errorf("source directory exceeds the %d-file reconciliation limit", maxFolderReconciliationItems)
		}
		if stat.Mode().IsRegular() && selected {
			entries = append(entries, folderImportEntry{
				Candidate: folderImportCandidate{RelativePath: item.RelativePath, SizeBytes: stat.Size(), SourceModifiedAt: stat.ModTime().UTC(), SHA256: item.SHA256},
				LocalPath: localRelative,
			})
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	seen := make(map[string]struct{}, len(items))
	for index := range items {
		if _, duplicate := seen[items[index].RelativePath]; duplicate {
			return nil, nil, fmt.Errorf("source directory contains duplicate normalized reconciliation path %q", items[index].RelativePath)
		}
		seen[items[index].RelativePath] = struct{}{}
	}
	return entries, items, nil
}

func validateFolderReconciliationPath(value string) error {
	if value == "" || !utf8.ValidString(value) || norm.NFC.String(value) != value || strings.ContainsAny(value, "\\:\x00") || strings.HasPrefix(value, "/") {
		return fmt.Errorf("source path %q cannot be represented by the library path contract", value)
	}
	for _, component := range strings.Split(value, "/") {
		if component == "" || component == "." || component == ".." {
			return fmt.Errorf("source path %q cannot be represented by the library path contract", value)
		}
		for _, char := range component {
			if unicode.IsControl(char) {
				return fmt.Errorf("source path %q contains a control character", value)
			}
		}
	}
	return nil
}

func folderImportFormatAccepted(format string, accepted []string) bool {
	for _, candidate := range accepted {
		if strings.EqualFold(strings.TrimSpace(candidate), format) {
			return true
		}
	}
	return false
}

func readFolderImportFormat(file *os.File) (string, error) {
	buffer := make([]byte, 16)
	count, err := io.ReadFull(file, buffer)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", err
	}
	buffer = buffer[:count]
	text := func(start, length int) string { return string(buffer[start : start+length]) }
	if len(buffer) >= 3 && buffer[0] == 0xff && buffer[1] == 0xd8 && buffer[2] == 0xff {
		return "jpeg", nil
	}
	if len(buffer) >= 8 && string(buffer[:8]) == "\x89PNG\r\n\x1a\n" {
		return "png", nil
	}
	if len(buffer) >= 6 && (text(0, 6) == "GIF87a" || text(0, 6) == "GIF89a") {
		return "gif", nil
	}
	if len(buffer) >= 16 && text(0, 4) == "RIFF" && text(8, 4) == "WEBP" && text(12, 3) == "VP8" {
		return "webp", nil
	}
	if len(buffer) >= 12 && text(4, 4) == "ftyp" {
		brand := text(8, 4)
		if brand == "avif" || brand == "avis" {
			return "avif", nil
		}
		if brand == "heic" {
			return "heic", nil
		}
	}
	if len(buffer) >= 4 && (text(0, 4) == "II*\x00" || text(0, 4) == "MM\x00*") {
		return "tiff", nil
	}
	if len(buffer) >= 2 && text(0, 2) == "BM" {
		return "bmp", nil
	}
	return "", nil
}

func unsupportedFolderImportOutcome(relative string) string {
	ext := strings.ToLower(filepath.Ext(relative))
	if mediaType := mime.TypeByExtension(ext); strings.HasPrefix(mediaType, "image/") {
		return "unsupported_format"
	}
	switch ext {
	case ".avif", ".bmp", ".cr2", ".dng", ".heic", ".heif", ".jpg", ".jpeg", ".nef", ".png", ".gif", ".raw", ".tif", ".tiff", ".webp":
		return "unsupported_format"
	default:
		return "unsupported_media"
	}
}

func submitFolderReconciliation(ctx context.Context, client folderImportHTTPClient, baseURL, libraryID, folderID string, items []folderReconciliationScanItem) (folderReconciliationRun, error) {
	var empty folderReconciliationRun
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if len(items) > maxFolderReconciliationItems {
		return empty, fmt.Errorf("folder reconciliation supports at most %d paths", maxFolderReconciliationItems)
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/folders/" + url.PathEscape(folderID) + "/reconciliations"
	run, err := folderImportRequest[folderReconciliationRun](ctx, client, baseURL, http.MethodPost, endpoint, map[string]int{"expected_item_count": len(items)})
	if err != nil {
		return empty, fmt.Errorf("start folder reconciliation: %w", err)
	}
	if run.ID == "" || run.LeaseToken == "" {
		return empty, fmt.Errorf("photo library created a reconciliation without a usable lease")
	}
	itemsEndpoint := endpoint + "/" + url.PathEscape(run.ID) + "/items"
	for offset := 0; offset < len(items); offset += maxImportCandidateBatch {
		end := offset + maxImportCandidateBatch
		if end > len(items) {
			end = len(items)
		}
		_, err = folderImportRequest[struct{}](ctx, client, baseURL, http.MethodPost, itemsEndpoint,
			map[string]any{"lease_token": run.LeaseToken, "items": items[offset:end]})
		if err != nil {
			return empty, fmt.Errorf("folder reconciliation %s remains incomplete after items %d-%d: %w", run.ID, offset+1, end, err)
		}
	}
	run, err = folderImportRequest[folderReconciliationRun](ctx, client, baseURL, http.MethodPost, endpoint+"/"+url.PathEscape(run.ID)+"/complete", map[string]string{"lease_token": run.LeaseToken})
	if err != nil {
		return empty, fmt.Errorf("folder reconciliation %s remains incomplete because completion failed: %w", run.ID, err)
	}
	return run, nil
}

func (h *handlers) folderReconcile(ctx cliapp.RunContext) error {
	libraryID, folderID, sourceDir := ctx.Positional("library-id"), ctx.Positional("folder-id"), strings.TrimSpace(ctx.Positional("source-dir"))
	if sourceDir == "" {
		return fmt.Errorf("source-dir is required")
	}
	requestCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	apiBase := strings.TrimRight(baseURL, "/")
	folders, err := folderImportRequest[struct {
		Folders []folderImportFolder `json:"folders"`
	}](requestCtx, client, apiBase, http.MethodGet,
		"/api/v1/library/libraries/"+url.PathEscape(libraryID)+"/folders", nil)
	if err != nil {
		return err
	}
	var settings *folderImportSettings
	for index := range folders.Folders {
		if folders.Folders[index].ID == folderID {
			settings = &folders.Folders[index].Settings
			break
		}
	}
	if settings == nil {
		return fmt.Errorf("source folder %q is not configured in collection %q", folderID, libraryID)
	}
	abs, err := filepath.Abs(sourceDir)
	if err != nil {
		return fmt.Errorf("resolve source directory: %w", err)
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return recordFolderUnavailableError(requestCtx, client, apiBase, libraryID, folderID, fmt.Errorf("inspect source directory: %w", err))
	}
	if !info.IsDir() {
		return fmt.Errorf("source-dir must name a directory, not a symlink or file")
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return recordFolderUnavailableError(requestCtx, client, apiBase, libraryID, folderID, fmt.Errorf("open source directory: %w", err))
	}
	defer root.Close()
	_, items, err := collectFolderImportManifest(requestCtx, root, *settings)
	if err != nil {
		return recordFolderUnavailableError(requestCtx, client, apiBase, libraryID, folderID, err)
	}
	run, err := submitFolderReconciliation(requestCtx, client, apiBase, libraryID, folderID, items)
	if err != nil {
		return err
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{folderReconciliationSummary(run)}})
}

func folderUnavailableReasonCode(err error) string {
	if os.IsPermission(err) {
		return "permission_denied"
	}
	if os.IsNotExist(err) || errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.EIO) {
		return "unavailable"
	}
	return ""
}

func recordFolderUnavailableError(ctx context.Context, client folderImportHTTPClient, baseURL, libraryID, folderID string, cause error) error {
	reasonCode := folderUnavailableReasonCode(cause)
	if reasonCode == "" || ctx.Err() != nil {
		return cause
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/folders/" + url.PathEscape(folderID) + "/reconciliations/unavailable"
	run, err := folderImportRequest[folderReconciliationRun](ctx, client, baseURL, http.MethodPost, endpoint, map[string]string{"reason_code": reasonCode})
	if err != nil {
		return fmt.Errorf("%w; could not persist unavailable scan history: %v", cause, err)
	}
	return fmt.Errorf("%w; recorded unavailable folder outcome %s (%s)", cause, run.ID, reasonCode)
}

func folderReconciliationSummary(run folderReconciliationRun) string {
	if run.FailureCode != "" {
		return fmt.Sprintf("Folder reconciliation %s (unavailable: %s): no paths were enumerated and no catalog paths were classified as missing", run.ID, run.FailureCode)
	}
	return fmt.Sprintf("Folder reconciliation %s (%s): %d observed, %d added, %d changed, %d unchanged, %d excluded, %d unsupported, %d missing, %d move candidates",
		run.ID, run.Status, run.ExpectedItemCount, run.AddedCount, run.ChangedCount, run.UnchangedCount, run.ExcludedCount, run.UnsupportedCount, run.MissingCount, run.MoveCandidateCount)
}

func (h *handlers) resumeFolderImportCategories(ctx context.Context, runContext cliapp.RunContext, client folderImportHTTPClient, apiBase, libraryID string, run folderImportRun) error {
	runBase := folderImportRunBase(libraryID, run.ID)
	items, err := listFolderImportCategoryRetryItems(ctx, client, apiBase, runBase)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return runContext.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Folder import %s is already complete; no category suggestions are pending", run.ID)}})
	}
	lease, err := folderImportRequest[folderImportLease](ctx, client, apiBase, http.MethodPost, runBase+"/category-lease", nil)
	if err != nil {
		return err
	}
	if lease.LeaseToken == "" {
		return fmt.Errorf("photo library returned an empty category retry lease")
	}
	heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
	leaseLost := make(chan error, 1)
	go heartbeatFolderImport(heartbeatCtx, client, apiBase, runBase, lease.LeaseToken, leaseLost)
	defer stopHeartbeat()
	categoryFailures := 0
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("folder import category suggestions cancelled: %w", err)
		}
		select {
		case err := <-leaseLost:
			return fmt.Errorf("photo import lease was lost: %w", err)
		default:
		}
		categoryErr := runFolderImportCategoryTask(ctx, client, apiBase, libraryID, runBase, lease.LeaseToken, item.RelativePath, item.AssetID)
		select {
		case leaseErr := <-leaseLost:
			return fmt.Errorf("photo import lease was lost: %w", leaseErr)
		default:
		}
		if categoryErr != nil {
			checkpointFolderImportCategoryFailure(ctx, client, apiBase, runBase, lease.LeaseToken, item.RelativePath, categoryErr)
			categoryFailures++
		}
	}
	stopHeartbeat()
	finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = folderImportRequest[struct{}](finishCtx, client, apiBase, http.MethodPatch, runBase,
		map[string]string{"lease_token": lease.LeaseToken, "status": "completed"})
	result := fmt.Sprintf("Folder import %s category suggestion retry finished", run.ID)
	if categoryFailures > 0 {
		result += fmt.Sprintf("; %d category suggestion task(s) failed and are available for retry", categoryFailures)
	}
	return runContext.RenderMutation(cliapp.MutationReport{Result: []string{result}})
}

func listFolderImportCategoryRetryItems(ctx context.Context, client folderImportHTTPClient, baseURL, runBase string) ([]folderImportRunItem, error) {
	cursor := ""
	seen := make(map[string]struct{})
	items := make([]folderImportRunItem, 0)
	for {
		values := url.Values{"limit": []string{"200"}}
		if cursor != "" {
			values.Set("cursor", cursor)
		}
		page, err := folderImportRequest[folderImportRunItemsPage](ctx, client, baseURL, http.MethodGet, runBase+"/items?"+values.Encode(), nil)
		if err != nil {
			return nil, fmt.Errorf("list folder import category retries: %w", err)
		}
		for _, item := range page.Items {
			if _, exists := seen[item.RelativePath]; exists {
				return nil, fmt.Errorf("photo library returned duplicate import item %q", item.RelativePath)
			}
			seen[item.RelativePath] = struct{}{}
			if item.State != "pending" && item.State != "failed" && item.State != "imported" && item.State != "skipped" {
				return nil, fmt.Errorf("import run path %q has unknown state %q", item.RelativePath, item.State)
			}
			if item.State == "imported" && item.AssetID != "" && (item.CategoryState == "pending" || item.CategoryState == "failed" || item.CategoryState == "running") {
				items = append(items, item)
			}
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return nil, fmt.Errorf("photo library returned a non-advancing import item cursor")
		}
		cursor = page.NextCursor
	}
	return items, nil
}

func (h *handlers) folderReconciliations(ctx cliapp.RunContext) error {
	return h.folderReconciliationRead(ctx, "reconciliations")
}

func (h *handlers) folderReconciliationItems(ctx cliapp.RunContext) error {
	return h.folderReconciliationRead(ctx, "reconciliations/"+url.PathEscape(ctx.Positional("run-id"))+"/items")
}

func (h *handlers) folderReconciliationRead(ctx cliapp.RunContext, suffix string) error {
	values := url.Values{}
	for _, name := range []string{"limit", "cursor"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/folders/" + url.PathEscape(ctx.Positional("folder-id")) + "/" + suffix
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}
