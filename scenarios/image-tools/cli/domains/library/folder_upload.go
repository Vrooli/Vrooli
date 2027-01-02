package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Count encoded bytes once per candidate, including paths that expand in JSON.
func (f *folderTransfer) manifest(ctx context.Context, entries []folderImportEntry, resume bool) error {
	endpoint, payload := f.runPath()+"/items", map[string]any{"lease_token": f.run.LeaseToken}
	if resume {
		endpoint, payload = f.runPath()+"/resume-check", map[string]any{"total_count": len(entries)}
	}
	batch := make([]folderImportCandidate, 0, maxImportCandidateBatch)
	size := 0
	flush := func() error {
		payload["candidates"] = batch
		_, err := folderImportRequest[struct{}](ctx, f.client, f.api, "POST", endpoint, payload)
		batch, size = batch[:0], 0
		return err
	}
	for _, entry := range entries {
		raw, err := json.Marshal(entry.Candidate)
		if err != nil {
			return err
		}
		if len(batch) == maxImportCandidateBatch || size+len(raw)+1 > maxImportCandidateBytes {
			if len(batch) == 0 {
				return errors.New("candidate exceeds the manifest size limit")
			}
			if err := flush(); err != nil {
				return err
			}
		}
		batch = append(batch, entry.Candidate)
		size += len(raw) + 1
	}
	return flush()
}

// A completed upload can retry category tasks from retained photos without
// touching source files. Other retries need an exact copy of the saved paths.
func (f *folderTransfer) retries(ctx context.Context, entries []folderImportEntry) ([]folderImportEntry, error) {
	listed := make(map[string]bool, len(entries))
	cursors := map[string]bool{}
	for cursor := ""; ; {
		if cursors[cursor] {
			return nil, errors.New("photo library repeated an import item cursor")
		}
		cursors[cursor] = true
		query := url.Values{"limit": {"200"}}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		page, err := folderImportRequest[folderImportRunItemsPage](ctx, f.client, f.api, "GET", f.runPath()+"/items?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if err := f.retryItem(item, listed); err != nil {
				return nil, err
			}
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	return pendingFiles(entries, listed)
}

func pendingFiles(entries []folderImportEntry, listed map[string]bool) ([]folderImportEntry, error) {
	if entries == nil {
		return nil, nil
	}
	if len(listed) != len(entries) {
		return nil, fmt.Errorf("import run lists %d of %d manifest paths", len(listed), len(entries))
	}
	pending := entries[:0]
	for _, entry := range entries {
		retry, ok := listed[entry.Candidate.RelativePath]
		if !ok {
			return nil, fmt.Errorf("import run is missing path %q", entry.Candidate.RelativePath)
		}
		if retry {
			pending = append(pending, entry)
		}
	}
	return pending, nil
}

func (f *folderTransfer) retryItem(item folderImportRunItem, listed map[string]bool) error {
	name := item.RelativePath
	if _, duplicate := listed[name]; duplicate {
		return fmt.Errorf("duplicate import path %q", name)
	}
	if err := validateFolderReconciliationPath(name); err != nil {
		return err
	}
	listed[name] = false
	switch item.State {
	case "pending", "failed":
		listed[name] = true
	case "skipped":
	case "imported":
		if item.AssetID != "" && slices.Contains([]string{"pending", "failed", "running"}, item.CategoryState) {
			f.categories = append(f.categories, item)
		}
	default:
		return fmt.Errorf("import run path %q has unknown state %q", name, item.State)
	}
	return nil
}

func (f *folderTransfer) upload(ctx context.Context, root *os.Root, entries []folderImportEntry, progress io.Writer) error {
	var failures []map[string]string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := f.uploadFile(ctx, root, entry)
		if err != nil {
			failures = append(failures, f.uploadFailure(entry.Candidate.RelativePath, err))
		} else {
			f.imported++
			if !result.Duplicate {
				f.suggest(ctx, entry.Candidate.RelativePath, result.Asset.ID)
			}
		}
		if len(failures) == 8 {
			if err := f.checkpoint(ctx, failures); err != nil {
				return err
			}
			failures = failures[:0]
		}
		if _, err := fmt.Fprintf(progress, "\rImported %d, skipped %d, failed %d of %d", f.imported, f.skipped, f.failed, len(entries)); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintln(progress)
	return f.checkpoint(ctx, failures)
}

func (f *folderTransfer) checkpoint(ctx context.Context, items []map[string]string) error {
	if len(items) == 0 {
		return nil
	}
	_, err := folderImportRequest[struct{}](ctx, f.client, f.api, "PATCH", f.runPath()+"/items", map[string]any{"lease_token": f.run.LeaseToken, "items": items})
	return err
}

func (f *folderTransfer) uploadFailure(name string, cause error) map[string]string {
	state, code := "failed", "upload_failed"
	var response *transferHTTPError
	if errors.As(cause, &response) {
		switch response.Status {
		case http.StatusUnsupportedMediaType:
			state, code = "skipped", "unsupported_media"
		case http.StatusUnprocessableEntity:
			code = "invalid_image"
			if strings.Contains(strings.ToLower(response.Body), "excluded by this source folder's settings") {
				state, code = "skipped", "excluded_by_settings"
			}
		case http.StatusRequestEntityTooLarge:
			code = "too_large"
		}
	}
	if state == "failed" {
		f.failed++
	} else {
		f.skipped++
	}
	return map[string]string{"relative_path": name, "state": state, "outcome_code": code, "error": cause.Error()}
}

// Check every path component before opening an explicitly selected file.
// Root confines the read even if the directory changes during these checks.
func openFolderFile(root *os.Root, local string) (*os.File, error) {
	if !fs.ValidPath(local) {
		return nil, fs.ErrInvalid
	}
	for name := local; name != "."; name = path.Dir(name) {
		info, err := root.Lstat(filepath.FromSlash(name))
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("source path contains symlink %q", name)
		}
		if name == local && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("source file %q must be regular", name)
		}
	}
	return root.Open(filepath.FromSlash(local))
}

func (f *folderTransfer) uploadFile(ctx context.Context, root *os.Root, entry folderImportEntry) (uploadReceipt, error) {
	var empty uploadReceipt
	file, err := openFolderFile(root, entry.LocalPath)
	if err != nil {
		return empty, err
	}
	defer file.Close()
	c := entry.Candidate
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range map[string]string{
		"source_folder_id": f.folder, "relative_path": c.RelativePath, "source_modified_at": c.SourceModifiedAt.Format(time.RFC3339Nano),
		"import_run_id": f.run.ID, "lease_token": f.run.LeaseToken,
	} {
		if err = writer.WriteField(key, value); err != nil {
			return empty, err
		}
	}
	part, err := writer.CreateFormFile("file", path.Base(c.RelativePath))
	if err != nil {
		return empty, err
	}
	if c.validSize() {
		body.Grow(int(c.SizeBytes) + 128)
	}
	digest, err := fingerprintFolderFile(file, c, part)
	if err != nil {
		return empty, err
	}
	if err = writer.Close(); err != nil {
		return empty, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(f.api, "/")+f.libraryPath()+"/import", &body)
	if err != nil {
		return empty, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return sendOriginal(f.client, req, f.library, digest, c.SizeBytes)
}
