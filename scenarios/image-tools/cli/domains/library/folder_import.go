package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

const (
	maxFolderImportFileBytes = 64 << 20
	maxImportCandidateBatch  = 500
	maxImportCandidateBytes  = 800 << 10
)

type folderImportSettings struct {
	Recursive         bool     `json:"recursive"`
	MaxDepth          int      `json:"max_depth"`
	PreserveHierarchy bool     `json:"preserve_hierarchy"`
	SuggestCategories bool     `json:"suggest_categories_on_import"`
	IncludePatterns   []string `json:"include_patterns"`
	ExcludePatterns   []string `json:"exclude_patterns"`
	AcceptedFormats   []string `json:"accepted_formats"`
}

type folderImportFolder struct {
	ID       string               `json:"id"`
	Settings folderImportSettings `json:"settings"`
}

type folderImportCandidate struct {
	RelativePath     string    `json:"relative_path"`
	SizeBytes        int64     `json:"size_bytes"`
	SourceModifiedAt time.Time `json:"source_modified_at"`
	SHA256           string    `json:"sha256,omitempty"`
}

type folderImportEntry struct {
	Candidate folderImportCandidate
	LocalPath string
}

type folderImportRun struct {
	ID         string               `json:"id"`
	LeaseToken string               `json:"lease_token"`
	FolderID   string               `json:"source_folder_id"`
	Status     string               `json:"status"`
	Settings   folderImportSettings `json:"settings"`
}

type folderImportLease struct {
	LeaseToken string `json:"lease_token"`
}

type folderImportRunItemsPage struct {
	Items      []folderImportRunItem `json:"items"`
	NextCursor string                `json:"next_cursor"`
}

type folderImportRunItem struct {
	RelativePath  string `json:"relative_path"`
	State         string `json:"state"`
	AssetID       string `json:"asset_id"`
	CategoryState string `json:"category_state"`
}

type folderImportUploadResult struct {
	Asset struct {
		ID string `json:"id"`
	} `json:"asset"`
	Duplicate bool `json:"duplicate"`
}

type folderImportHTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// folderImport traverses only regular files beneath source-dir. The absolute
// path is local CLI input: requests contain the configured folder ID and
// normalized relative paths only.
func (h *handlers) folderImport(ctx cliapp.RunContext) error {
	libraryID := ctx.Positional("library-id")
	folderID := ctx.Positional("folder-id")
	sourceDir := strings.TrimSpace(ctx.Positional("source-dir"))
	if sourceDir == "" {
		return fmt.Errorf("source-dir is required")
	}
	requestCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	apiBase := strings.TrimRight(baseURL, "/")
	resumeRunID := strings.TrimSpace(ctx.Flag("resume-run"))
	var err error
	var settings folderImportSettings
	var run folderImportRun
	if resumeRunID != "" {
		runBase := folderImportRunBase(libraryID, resumeRunID)
		run, err = folderImportRequest[folderImportRun](requestCtx, client, apiBase, http.MethodGet, runBase, nil)
		if err != nil {
			return err
		}
		if run.ID != resumeRunID || run.FolderID != folderID {
			return fmt.Errorf("import run %q does not belong to source folder %q", resumeRunID, folderID)
		}
		settings = run.Settings
	} else {
		folders, err := folderImportRequest[struct {
			Folders []folderImportFolder `json:"folders"`
		}](requestCtx, client, apiBase, http.MethodGet,
			"/api/v1/library/libraries/"+url.PathEscape(libraryID)+"/folders", nil)
		if err != nil {
			return err
		}
		var folder *folderImportFolder
		for index := range folders.Folders {
			if folders.Folders[index].ID == folderID {
				folder = &folders.Folders[index]
				break
			}
		}
		if folder == nil {
			return fmt.Errorf("source folder %q is not configured in collection %q", folderID, libraryID)
		}
		settings = folder.Settings
	}
	if resumeRunID != "" && run.Status == "completed" {
		if !settings.SuggestCategories {
			return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Folder import %s is already complete; saved category suggestions are disabled", run.ID)}})
		}
		return h.resumeFolderImportCategories(requestCtx, ctx, client, apiBase, libraryID, run)
	}
	absolute, err := filepath.Abs(sourceDir)
	if err != nil {
		return fmt.Errorf("resolve source directory: %w", err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return recordFolderUnavailableError(requestCtx, client, apiBase, libraryID, folderID, fmt.Errorf("inspect source directory: %w", err))
	}
	if !info.IsDir() {
		return fmt.Errorf("source-dir must name a directory, not a symlink or file")
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return recordFolderUnavailableError(requestCtx, client, apiBase, libraryID, folderID, fmt.Errorf("open source directory: %w", err))
	}
	defer root.Close()
	entries, reconciliationItems, err := collectFolderImportManifest(requestCtx, root, settings)
	if err != nil {
		return recordFolderUnavailableError(requestCtx, client, apiBase, libraryID, folderID, err)
	}
	if len(reconciliationItems) > maxFolderReconciliationItems {
		return fmt.Errorf("source directory contains %d regular files; reconciliation supports at most %d", len(reconciliationItems), maxFolderReconciliationItems)
	}
	reconciliation, err := submitFolderReconciliation(requestCtx, client, apiBase, libraryID, folderID, reconciliationItems)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("%s; no importable regular files matched this folder's path rules", folderReconciliationSummary(reconciliation))}})
	}

	var retryPaths map[string]bool
	var categoryRetries []folderImportRunItem
	if resumeRunID != "" {
		runBase := folderImportRunBase(libraryID, resumeRunID)
		if err := verifyFolderImportResumeManifest(requestCtx, client, apiBase, runBase, entries); err != nil {
			return err
		}
		retryPaths, categoryRetries, err = listFolderImportRetryPaths(requestCtx, client, apiBase, runBase, entries)
		if err != nil {
			return err
		}
		lease, claimErr := folderImportRequest[folderImportLease](requestCtx, client, apiBase, http.MethodPost, runBase+"/resume", nil)
		if claimErr != nil {
			return claimErr
		}
		run.LeaseToken = lease.LeaseToken
	} else {
		endpoint := "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/folders/" + url.PathEscape(folderID) + "/runs"
		run, err = folderImportRequest[folderImportRun](requestCtx, client, apiBase, http.MethodPost, endpoint, nil)
		if err != nil {
			return err
		}
	}
	if run.ID == "" || run.LeaseToken == "" {
		return fmt.Errorf("photo library created an import run without a usable lease")
	}
	runBase := "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/runs/" + url.PathEscape(run.ID)
	status := "failed"
	if run.Status == "completed" {
		status = "completed"
	}
	leaseToken := run.LeaseToken
	heartbeatCtx, stopHeartbeat := context.WithCancel(requestCtx)
	leaseLost := make(chan error, 1)
	go heartbeatFolderImport(heartbeatCtx, client, apiBase, runBase, leaseToken, leaseLost)
	defer stopHeartbeat()
	defer func() {
		finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = folderImportRequest[struct{}](finishCtx, client, apiBase, http.MethodPatch, runBase,
			map[string]string{"lease_token": leaseToken, "status": status})
	}()

	if resumeRunID == "" {
		if err := appendFolderImportCandidates(requestCtx, client, apiBase, runBase, leaseToken, entries); err != nil {
			return err
		}
		started, err := folderImportRequest[folderImportLease](requestCtx, client, apiBase, http.MethodPost, runBase+"/start", map[string]string{"lease_token": leaseToken})
		if err != nil {
			return err
		}
		leaseToken = started.LeaseToken
		if leaseToken == "" {
			return fmt.Errorf("photo library started an import run without a lease")
		}
	}
	stopHeartbeat()
	heartbeatCtx, stopHeartbeat = context.WithCancel(requestCtx)
	go heartbeatFolderImport(heartbeatCtx, client, apiBase, runBase, leaseToken, leaseLost)
	defer stopHeartbeat()

	updates := make([]map[string]string, 0, 100)
	imported, skipped, failed := 0, 0, 0
	categoryFailures := 0
	for _, entry := range entries {
		if retryPaths != nil && !retryPaths[entry.Candidate.RelativePath] {
			continue
		}
		if err := requestCtx.Err(); err != nil {
			status = "cancelled"
			return fmt.Errorf("folder import cancelled after %d imported, %d skipped, and %d failed files", imported, skipped, failed)
		}
		select {
		case err := <-leaseLost:
			return fmt.Errorf("photo import lease was lost: %w", err)
		default:
		}
		if entry.Candidate.SizeBytes > maxFolderImportFileBytes {
			updates = append(updates, importItemUpdate(entry.Candidate.RelativePath, "failed", "too_large", "photo exceeds the 64 MiB upload limit"))
			failed++
		} else {
			upload, err := uploadFolderImportFile(requestCtx, client, apiBase, libraryID, folderID, run.ID, leaseToken, root, entry)
			if err == nil {
				imported++
				if settings.SuggestCategories && !upload.Duplicate && upload.Asset.ID != "" {
					categoryErr := runFolderImportCategoryTask(requestCtx, client, apiBase, libraryID, runBase, leaseToken, entry.Candidate.RelativePath, upload.Asset.ID)
					select {
					case leaseErr := <-leaseLost:
						return fmt.Errorf("photo import lease was lost: %w", leaseErr)
					default:
					}
					if categoryErr != nil {
						checkpointFolderImportCategoryFailure(requestCtx, client, apiBase, runBase, leaseToken, entry.Candidate.RelativePath, categoryErr)
						categoryFailures++
					}
				}
			} else {
				statusCode, message := folderImportHTTPError(err)
				switch statusCode {
				case http.StatusUnsupportedMediaType:
					updates = append(updates, importItemUpdate(entry.Candidate.RelativePath, "skipped", "unsupported_media", message))
					skipped++
				case http.StatusUnprocessableEntity:
					if strings.Contains(strings.ToLower(message), "excluded by this source folder's settings") {
						updates = append(updates, importItemUpdate(entry.Candidate.RelativePath, "skipped", "excluded_by_settings", message))
						skipped++
					} else {
						updates = append(updates, importItemUpdate(entry.Candidate.RelativePath, "failed", "invalid_image", message))
						failed++
					}
				case http.StatusRequestEntityTooLarge:
					updates = append(updates, importItemUpdate(entry.Candidate.RelativePath, "failed", "too_large", message))
					failed++
				default:
					if requestCtx.Err() != nil {
						status = "cancelled"
						return fmt.Errorf("folder import cancelled after %d imported, %d skipped, and %d failed files", imported, skipped, failed)
					}
					updates = append(updates, importItemUpdate(entry.Candidate.RelativePath, "failed", "upload_failed", message))
					failed++
				}
			}
		}
		if len(updates) == 8 {
			if err := flushFolderImportUpdates(requestCtx, client, apiBase, runBase, leaseToken, updates); err != nil {
				return err
			}
			updates = updates[:0]
		}
		if _, err := fmt.Fprintf(ctx.Stderr(), "\rImported %d, skipped %d, failed %d of %d", imported, skipped, failed, len(entries)); err != nil {
			return err
		}
	}
	if len(updates) > 0 {
		if err := flushFolderImportUpdates(requestCtx, client, apiBase, runBase, leaseToken, updates); err != nil {
			return err
		}
	}
	if settings.SuggestCategories && len(categoryRetries) > 0 {
		for _, item := range categoryRetries {
			if item.State != "imported" || item.AssetID == "" || (item.CategoryState != "pending" && item.CategoryState != "failed" && item.CategoryState != "running") {
				continue
			}
			if err := requestCtx.Err(); err != nil {
				status = "cancelled"
				return fmt.Errorf("folder import category suggestions cancelled: %w", err)
			}
			select {
			case err := <-leaseLost:
				return fmt.Errorf("photo import lease was lost: %w", err)
			default:
			}
			categoryErr := runFolderImportCategoryTask(requestCtx, client, apiBase, libraryID, runBase, leaseToken, item.RelativePath, item.AssetID)
			select {
			case leaseErr := <-leaseLost:
				return fmt.Errorf("photo import lease was lost: %w", leaseErr)
			default:
			}
			if categoryErr != nil {
				checkpointFolderImportCategoryFailure(requestCtx, client, apiBase, runBase, leaseToken, item.RelativePath, categoryErr)
				categoryFailures++
			}
		}
	}
	status = "completed"
	if failed > 0 {
		status = "failed"
	}
	_, _ = fmt.Fprintln(ctx.Stderr())
	result := fmt.Sprintf("%s; folder import %s: %d imported, %d skipped, %d failed (%d files total)", folderReconciliationSummary(reconciliation), run.ID, imported, skipped, failed, len(entries))
	if categoryFailures > 0 {
		result += fmt.Sprintf("; %d category suggestion task(s) failed and are available for retry", categoryFailures)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{result}})
}

func matchesFolderImportPatterns(patterns []string, value string, emptyResult bool) bool {
	if len(patterns) == 0 {
		return emptyResult
	}
	for _, pattern := range patterns {
		if folderImportGlobMatch(pattern, value) {
			return true
		}
	}
	return false
}

// folderImportGlobMatch mirrors the photo library's browser glob contract.
func folderImportGlobMatch(pattern, value string) bool {
	var expression strings.Builder
	expression.WriteByte('^')
	for index := 0; index < len(pattern); index++ {
		switch pattern[index] {
		case '*':
			if index+1 < len(pattern) && pattern[index+1] == '*' {
				if index+2 < len(pattern) && pattern[index+2] == '/' {
					expression.WriteString("(?:.*/)?")
					index += 2
				} else {
					expression.WriteString(".*")
					index++
				}
			} else {
				expression.WriteString("[^/]*")
			}
		case '?':
			expression.WriteString("[^/]")
		default:
			if strings.ContainsRune(".^$+()[]{}|\\", rune(pattern[index])) {
				expression.WriteByte('\\')
			}
			expression.WriteByte(pattern[index])
		}
	}
	expression.WriteByte('$')
	return folderImportRegexMatch(expression.String(), value)
}

func folderImportRegexMatch(expression, value string) bool {
	compiled, err := regexp.Compile(expression)
	return err == nil && compiled.MatchString(value)
}

func flattenedFolderImportPath(relative string) string {
	sum := sha256.Sum256([]byte(relative))
	suffix := hex.EncodeToString(sum[:6])
	base := path.Base(relative)
	dot := strings.LastIndex(base, ".")
	stem, extension := base, ""
	if dot > 0 {
		stem, extension = base[:dot], base[dot:]
	}
	parent := ""
	if directory := path.Dir(relative); directory != "." {
		parent = strings.ReplaceAll(directory, "/", "_") + "__"
	}
	return parent + stem + "~" + suffix + extension
}

func appendFolderImportCandidates(ctx context.Context, client folderImportHTTPClient, baseURL, runBase, leaseToken string, entries []folderImportEntry) error {
	const endpoint = "/items"
	batch := make([]folderImportCandidate, 0, maxImportCandidateBatch)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		_, err := folderImportRequest[struct{}](ctx, client, baseURL, http.MethodPost, runBase+endpoint,
			map[string]any{"lease_token": leaseToken, "candidates": batch})
		batch = batch[:0]
		return err
	}
	for _, entry := range entries {
		batch = append(batch, entry.Candidate)
		encoded, err := json.Marshal(map[string]any{"lease_token": leaseToken, "candidates": batch})
		if err != nil {
			return fmt.Errorf("encode folder import manifest: %w", err)
		}
		if len(batch) > maxImportCandidateBatch || len(encoded) > maxImportCandidateBytes {
			last := batch[len(batch)-1]
			batch = batch[:len(batch)-1]
			if err := flush(); err != nil {
				return fmt.Errorf("save folder import manifest: %w", err)
			}
			batch = append(batch, last)
		}
	}
	if err := flush(); err != nil {
		return fmt.Errorf("save folder import manifest: %w", err)
	}
	return nil
}

func folderImportRunBase(libraryID, runID string) string {
	return "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/runs/" + url.PathEscape(runID)
}

// verifyFolderImportResumeManifest checks the complete reselected manifest in
// bounded batches before the resume endpoint can reacquire the durable run.
func verifyFolderImportResumeManifest(ctx context.Context, client folderImportHTTPClient, baseURL, runBase string, entries []folderImportEntry) error {
	const maxResumeCheckBytes = maxImportCandidateBytes
	batch := make([]folderImportCandidate, 0, maxImportCandidateBatch)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		_, err := folderImportRequest[struct{}](ctx, client, baseURL, http.MethodPost, runBase+"/resume-check",
			map[string]any{"total_count": len(entries), "candidates": batch})
		batch = batch[:0]
		return err
	}
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if _, ok := seen[entry.Candidate.RelativePath]; ok {
			return fmt.Errorf("reselected source directory contains duplicate import path %q", entry.Candidate.RelativePath)
		}
		seen[entry.Candidate.RelativePath] = struct{}{}
		batch = append(batch, entry.Candidate)
		encoded, err := json.Marshal(map[string]any{"total_count": len(entries), "candidates": batch})
		if err != nil {
			return fmt.Errorf("encode folder import resume manifest: %w", err)
		}
		if len(batch) > maxImportCandidateBatch || len(encoded) > maxResumeCheckBytes {
			last := batch[len(batch)-1]
			batch = batch[:len(batch)-1]
			if err := flush(); err != nil {
				return fmt.Errorf("verify folder import resume manifest: %w", err)
			}
			batch = append(batch, last)
		}
	}
	if err := flush(); err != nil {
		return fmt.Errorf("verify folder import resume manifest: %w", err)
	}
	return nil
}

// listFolderImportRetryPaths pages the durable item state and selects only
// pending and failed paths. Imported and skipped paths are never uploaded on
// resume.
func listFolderImportRetryPaths(ctx context.Context, client folderImportHTTPClient, baseURL, runBase string, entries []folderImportEntry) (map[string]bool, []folderImportRunItem, error) {
	selected := make(map[string]bool, len(entries))
	for _, entry := range entries {
		selected[entry.Candidate.RelativePath] = false
	}
	cursor := ""
	listed := make(map[string]struct{}, len(entries))
	categoryRetries := make([]folderImportRunItem, 0)
	for {
		values := url.Values{"limit": []string{"200"}}
		if cursor != "" {
			values.Set("cursor", cursor)
		}
		page, err := folderImportRequest[folderImportRunItemsPage](ctx, client, baseURL, http.MethodGet, runBase+"/items?"+values.Encode(), nil)
		if err != nil {
			return nil, nil, fmt.Errorf("list folder import run items: %w", err)
		}
		for _, item := range page.Items {
			if _, ok := selected[item.RelativePath]; !ok {
				return nil, nil, fmt.Errorf("import run contains a path outside the selected folder manifest: %q", item.RelativePath)
			}
			if _, ok := listed[item.RelativePath]; ok {
				return nil, nil, fmt.Errorf("photo library returned duplicate import item %q", item.RelativePath)
			}
			listed[item.RelativePath] = struct{}{}
			switch item.State {
			case "pending", "failed":
				selected[item.RelativePath] = true
			case "imported", "skipped":
			default:
				return nil, nil, fmt.Errorf("import run path %q has unknown state %q", item.RelativePath, item.State)
			}
			if item.State == "imported" && (item.CategoryState == "pending" || item.CategoryState == "failed" || item.CategoryState == "running") {
				categoryRetries = append(categoryRetries, item)
			}
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return nil, nil, fmt.Errorf("photo library returned a non-advancing import item cursor")
		}
		cursor = page.NextCursor
	}
	if len(listed) != len(entries) {
		return nil, nil, fmt.Errorf("import run item list is incomplete: found %d of %d manifest paths", len(listed), len(entries))
	}
	return selected, categoryRetries, nil
}

func uploadFolderImportFile(ctx context.Context, client folderImportHTTPClient, baseURL, libraryID, folderID, runID, leaseToken string, root *os.Root, entry folderImportEntry) (folderImportUploadResult, error) {
	var result folderImportUploadResult
	file, err := root.Open(entry.LocalPath)
	if err != nil {
		return result, fmt.Errorf("open relative source file %q: %w", entry.Candidate.RelativePath, err)
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return result, fmt.Errorf("inspect relative source file %q: %w", entry.Candidate.RelativePath, err)
	}
	if !stat.Mode().IsRegular() || stat.Size() != entry.Candidate.SizeBytes || !stat.ModTime().UTC().Equal(entry.Candidate.SourceModifiedAt) {
		return result, fmt.Errorf("source file changed after manifest scan: %s", entry.Candidate.RelativePath)
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return result, fmt.Errorf("verify relative source file %q: %w", entry.Candidate.RelativePath, err)
	}
	if entry.Candidate.SHA256 != "" && hex.EncodeToString(digest.Sum(nil)) != entry.Candidate.SHA256 {
		return result, fmt.Errorf("source file changed after manifest scan: %s", entry.Candidate.RelativePath)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return result, fmt.Errorf("rewind relative source file %q: %w", entry.Candidate.RelativePath, err)
	}

	reader, writer := io.Pipe()
	multipartWriter := multipart.NewWriter(writer)
	go func() {
		defer writer.Close()
		defer multipartWriter.Close()
		for name, value := range map[string]string{
			"source_folder_id":   folderID,
			"relative_path":      entry.Candidate.RelativePath,
			"source_modified_at": entry.Candidate.SourceModifiedAt.Format(time.RFC3339Nano),
			"import_run_id":      runID,
			"lease_token":        leaseToken,
		} {
			if err := multipartWriter.WriteField(name, value); err != nil {
				_ = writer.CloseWithError(err)
				return
			}
		}
		part, err := multipartWriter.CreateFormFile("file", path.Base(entry.Candidate.RelativePath))
		if err != nil {
			_ = writer.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, file); err != nil {
			_ = writer.CloseWithError(err)
			return
		}
	}()
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/import"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+endpoint, reader)
	if err != nil {
		_ = reader.CloseWithError(err)
		return result, fmt.Errorf("build photo upload request: %w", err)
	}
	req.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	response, err := client.Do(req)
	if err != nil {
		_ = reader.CloseWithError(err)
		return result, err
	}
	defer response.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return result, readErr
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return result, folderImportStatusError{status: response.StatusCode, message: strings.TrimSpace(string(body))}
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Asset.ID == "" {
		return result, fmt.Errorf("photo upload endpoint returned an invalid asset")
	}
	return result, nil
}

type folderImportStatusError struct {
	status  int
	message string
}

func (e folderImportStatusError) Error() string {
	return fmt.Sprintf("photo upload failed (%d): %s", e.status, e.message)
}

func folderImportHTTPError(err error) (int, string) {
	var statusErr folderImportStatusError
	if errors.As(err, &statusErr) {
		return statusErr.status, statusErr.message
	}
	return 0, err.Error()
}

func importItemUpdate(relativePath, state, outcomeCode, message string) map[string]string {
	item := map[string]string{"relative_path": relativePath, "state": state}
	if outcomeCode != "" {
		item["outcome_code"] = outcomeCode
	}
	if message != "" {
		item["error"] = message
	}
	return item
}

func flushFolderImportUpdates(ctx context.Context, client folderImportHTTPClient, baseURL, runBase, leaseToken string, items []map[string]string) error {
	for offset := 0; offset < len(items); offset += 8 {
		end := offset + 8
		if end > len(items) {
			end = len(items)
		}
		_, err := folderImportRequest[struct{}](ctx, client, baseURL, http.MethodPatch, runBase+"/items",
			map[string]any{"lease_token": leaseToken, "items": items[offset:end]})
		if err != nil {
			return fmt.Errorf("record folder import outcomes: %w", err)
		}
	}
	return nil
}

func heartbeatFolderImport(ctx context.Context, client folderImportHTTPClient, baseURL, runBase, leaseToken string, lost chan<- error) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, err := folderImportRequest[struct{}](ctx, client, baseURL, http.MethodPatch, runBase+"/lease", map[string]string{"lease_token": leaseToken})
			if err != nil {
				select {
				case lost <- err:
				default:
				}
				return
			}
		}
	}
}

func folderImportRequest[T any](ctx context.Context, client folderImportHTTPClient, baseURL, method, endpoint string, payload any) (T, error) {
	var result T
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return result, fmt.Errorf("encode photo library request: %w", err)
		}
		body = strings.NewReader(string(encoded))
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(baseURL, "/")+endpoint, body)
	if err != nil {
		return result, fmt.Errorf("build photo library request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		return result, fmt.Errorf("photo library %s: %w", strings.ToLower(method), err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil {
		return result, fmt.Errorf("read photo library response: %w", err)
	}
	if len(data) > 1<<20 {
		return result, fmt.Errorf("photo library response exceeds 1 MiB")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return result, fmt.Errorf("photo library request failed (%d): %s", response.StatusCode, strings.TrimSpace(string(data)))
	}
	if len(data) == 0 {
		return result, nil
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("decode photo library response: %w", err)
	}
	return result, nil
}
