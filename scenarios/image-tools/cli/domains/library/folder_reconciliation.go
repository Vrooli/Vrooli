package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/vrooli/cli-core/cliapp"
	"golang.org/x/text/unicode/norm"
)

const maxFolderReconciliationItems = 250000

type folderReconciliationScanItem struct {
	folderImportCandidate
	Disposition string `json:"disposition"`
	OutcomeCode string `json:"outcome_code,omitempty"`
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

func openFolderRoot(source string) (*os.Root, error) {
	if strings.TrimSpace(source) == "" {
		return nil, errors.New("source-dir is required")
	}
	source = filepath.Clean(source)
	before, err := os.Lstat(source)
	if err != nil {
		return nil, fmt.Errorf("inspect source directory: %w", err)
	}
	if !before.IsDir() {
		return nil, errors.New("source-dir must name a directory, not a symlink or file")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, fmt.Errorf("open source directory: %w", err)
	}
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		root.Close()
		return nil, errors.New("source directory changed while opening it")
	}
	return root, nil
}

func validateFolderReconciliationPath(name string) error {
	if name == "." || !fs.ValidPath(name) || !norm.NFC.IsNormalString(name) || strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("source path %q cannot be represented by the library path contract", name)
	}
	return nil
}

// Compile the same slash-separated globs as the API worker once per scan.
func folderPattern(patterns []string) (*regexp.Regexp, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	rewrite := strings.NewReplacer(`\*\*/`, "(?:.*/)?", `\*\*`, ".*", `\*`, "[^/]*", `\?`, "[^/]")
	expressions := make([]string, len(patterns))
	for i, p := range patterns {
		expressions[i] = rewrite.Replace(regexp.QuoteMeta(strings.TrimSpace(p)))
	}
	return regexp.Compile("^(?:" + strings.Join(expressions, "|") + ")$")
}

type folderSelection struct {
	folderImportSettings
	include, exclude *regexp.Regexp
}

func selectFolderFiles(settings folderImportSettings) (folderSelection, error) {
	selection := folderSelection{folderImportSettings: settings}
	var err error
	selection.include, err = folderPattern(settings.IncludePatterns)
	if err == nil {
		selection.exclude, err = folderPattern(settings.ExcludePatterns)
	}
	return selection, err
}

func (s folderSelection) accepts(name string) bool {
	depth := strings.Count(name, "/") + 1
	if !s.Recursive && depth > 1 || s.MaxDepth > 0 && depth > s.MaxDepth {
		return false
	}
	return (s.include == nil || s.include.MatchString(name)) && (s.exclude == nil || !s.exclude.MatchString(name))
}

// Walk the opened directory handle so a renamed source cannot switch the
// scan to a different tree. One observation feeds comparison and upload.
func collectFolderImportManifest(ctx context.Context, root *os.Root, settings folderImportSettings) ([]folderImportEntry, []folderReconciliationScanItem, error) {
	selection, err := selectFolderFiles(settings)
	if err != nil {
		return nil, nil, err
	}
	var entries []folderImportEntry
	var items []folderReconciliationScanItem
	seen := map[string]bool{}
	err = fs.WalkDir(root.FS(), ".", func(local string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("scan source directory: %w", err)
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if len(items) >= maxFolderReconciliationItems {
			return fmt.Errorf("source directory exceeds the %d-file reconciliation limit", maxFolderReconciliationItems)
		}
		item, err := selection.observe(root, local, d)
		if err != nil {
			return err
		}
		if seen[item.RelativePath] {
			return fmt.Errorf("duplicate normalized source path %q", item.RelativePath)
		}
		seen[item.RelativePath] = true
		items = append(items, item)
		if item.Disposition == "importable" {
			entries = append(entries, folderImportEntry{Candidate: item.folderImportCandidate, LocalPath: local})
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return entries, items, ctx.Err()
}

func (s folderSelection) observe(root *os.Root, local string, d fs.DirEntry) (item folderReconciliationScanItem, err error) {
	if d.Type()&os.ModeSymlink != 0 {
		return item, fmt.Errorf("source directory contains symlink %q", local)
	}
	name := norm.NFC.String(local)
	if err = validateFolderReconciliationPath(name); err != nil {
		return item, err
	}
	info, err := d.Info()
	if err != nil {
		return item, err
	}
	item.folderImportCandidate = folderImportCandidate{RelativePath: name, SizeBytes: info.Size(), SourceModifiedAt: info.ModTime().UTC()}
	if !s.PreserveHierarchy {
		item.RelativePath = flattenedFolderImportPath(name)
	}
	switch {
	case !info.Mode().IsRegular():
		item.Disposition, item.OutcomeCode = "unsupported", "unsupported_media"
	case !s.accepts(name):
		item.Disposition, item.OutcomeCode = "excluded", "excluded_by_settings"
	case info.Size() == 0:
		item.Disposition, item.OutcomeCode = "unsupported", "empty_file"
	default:
		err = inspectFolderFile(root, local, s.AcceptedFormats, &item)
	}
	return
}

func inspectFolderFile(root *os.Root, local string, formats []string, item *folderReconciliationScanItem) error {
	file, err := root.Open(filepath.FromSlash(local))
	if err != nil {
		return err
	}
	defer file.Close()
	kind, err := readFolderImportFormat(file)
	if err != nil {
		return err
	}
	switch {
	case kind == "":
		item.Disposition, item.OutcomeCode = "unsupported", unsupportedFolderImportOutcome(local)
	case len(formats) > 0 && !slices.Contains(formats, kind):
		item.Disposition, item.OutcomeCode = "excluded", "excluded_by_settings"
	case item.SizeBytes > maxFolderImportFileBytes:
		item.Disposition, item.OutcomeCode = "unsupported", "too_large"
	default:
		item.Disposition = "importable"
		item.SHA256, err = fingerprintFolderFile(file, item.folderImportCandidate, io.Discard)
	}
	return err
}

func (c folderImportCandidate) validSize() bool {
	return c.SizeBytes > 0 && c.SizeBytes <= maxFolderImportFileBytes
}

// The upload hashes the exact bytes placed in the request, with no second
// seek into a file that could change between verification and transfer.
func fingerprintFolderFile(file *os.File, c folderImportCandidate, dst io.Writer) (string, error) {
	if !c.validSize() {
		return "", fmt.Errorf("file %q must contain 1 byte to 64 MiB", c.RelativePath)
	}
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, digest), io.LimitReader(file, c.SizeBytes+1))
	if err != nil {
		return "", err
	}
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	sha := hex.EncodeToString(digest.Sum(nil))
	if !info.Mode().IsRegular() || info.Size() != c.SizeBytes || n != c.SizeBytes || !info.ModTime().Equal(c.SourceModifiedAt) || (c.SHA256 != "" && sha != c.SHA256) {
		return "", fmt.Errorf("source file changed during import: %s", c.RelativePath)
	}
	return sha, nil
}

func readFolderImportFormat(file *os.File) (string, error) {
	var buf [512]byte
	n, err := file.ReadAt(buf[:], 0)
	if err != nil && err != io.EOF {
		return "", err
	}
	return folderFormat(buf[:n]), nil
}

func folderFormat(buf []byte) string {
	if len(buf) >= 12 && string(buf[4:8]) == "ftyp" {
		switch string(buf[8:12]) {
		case "avif", "avis":
			return "avif"
		case "heic":
			return "heic"
		case "qt  ":
			return "mov"
		default:
			return "mp4"
		}
	}
	if len(buf) >= 4 && (string(buf[:4]) == "II*\x00" || string(buf[:4]) == "MM\x00*") {
		return "tiff"
	}
	return folderFormats[http.DetectContentType(buf)]
}

var folderFormats = map[string]string{
	"image/jpeg": "jpeg", "image/png": "png", "image/gif": "gif", "image/webp": "webp", "image/bmp": "bmp", "video/webm": "webm",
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

func (r folderReconciliationRun) matches(f *folderTransfer, n int) bool {
	return r.LibraryID == f.library && r.SourceFolderID == f.folder && r.ExpectedItemCount == n
}

func (r folderReconciliationRun) confirms(run folderReconciliationRun) bool {
	return r.ID == run.ID && r.Status == "completed" && r.LibraryID == run.LibraryID && r.SourceFolderID == run.SourceFolderID && r.ExpectedItemCount == run.ExpectedItemCount
}

func (f *folderTransfer) compare(ctx context.Context, items []folderReconciliationScanItem) (folderReconciliationRun, error) {
	base := f.folderPath() + "/reconciliations"
	run, err := folderImportRequest[folderReconciliationRun](ctx, f.client, f.api, "POST", base, map[string]int{"expected_item_count": len(items)})
	if err != nil {
		return run, fmt.Errorf("start folder reconciliation: %w", err)
	}
	if run.ID == "" || run.LeaseToken == "" || !run.matches(f, len(items)) {
		return run, errors.New("photo library created a reconciliation without a usable lease")
	}
	base += "/" + url.PathEscape(run.ID)
	for batch := range slices.Chunk(items, maxImportCandidateBatch) {
		_, err = folderImportRequest[struct{}](ctx, f.client, f.api, "POST", base+"/items", map[string]any{"lease_token": run.LeaseToken, "items": batch})
		if err != nil {
			return run, fmt.Errorf("folder reconciliation %s remains incomplete: %w", run.ID, err)
		}
	}
	completed, err := folderImportRequest[folderReconciliationRun](ctx, f.client, f.api, "POST", base+"/complete", map[string]string{"lease_token": run.LeaseToken})
	if err == nil && !completed.confirms(run) {
		err = errors.New("folder reconciliation did not confirm the selected source and scan")
	}
	return completed, err
}

func (f *folderTransfer) unavailable(ctx context.Context, cause error) error {
	if ctx.Err() != nil {
		return cause
	}
	var reason string
	switch {
	case errors.Is(cause, os.ErrPermission):
		reason = "permission_denied"
	case errors.Is(cause, os.ErrNotExist), errors.Is(cause, syscall.ENODEV), errors.Is(cause, syscall.EIO):
		reason = "unavailable"
	default:
		return cause
	}
	run, err := folderImportRequest[folderReconciliationRun](ctx, f.client, f.api, "POST", f.folderPath()+"/reconciliations/unavailable", map[string]string{"reason_code": reason})
	if err != nil {
		return fmt.Errorf("%w. Could not save scan history: %v", cause, err)
	}
	return fmt.Errorf("%w. Recorded unavailable folder outcome %s (%s)", cause, run.ID, reason)
}

func folderReconciliationSummary(run folderReconciliationRun) string {
	if run.FailureCode != "" {
		return fmt.Sprintf("Folder reconciliation %s (unavailable: %s): no paths were enumerated and no catalog paths were classified as missing", run.ID, run.FailureCode)
	}
	return fmt.Sprintf("Folder reconciliation %s (%s): %d observed, %d added, %d changed, %d unchanged, %d excluded, %d unsupported, %d missing, %d move candidates",
		run.ID, run.Status, run.ExpectedItemCount, run.AddedCount, run.ChangedCount, run.UnchangedCount, run.ExcludedCount, run.UnsupportedCount, run.MissingCount, run.MoveCandidateCount)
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
