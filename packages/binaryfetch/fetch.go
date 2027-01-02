package binaryfetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Target is the fetch spec for one binary on one os/arch. It mirrors the
// data-declared tool.json source target, decoupled from the platform structs so
// this package stays standard-library-only.
type Target struct {
	// Authorization is resolved by the trusted owner immediately before download.
	Authorization *BearerAuthorization `json:"-"`
	// Name is the installed binary's final filename (the command name).
	Name string
	// URL is the download location of the binary or archive.
	URL string
	// SHA256 is the mandatory lower/upper-hex digest of the downloaded bytes
	// (the archive when archived, else the raw binary).
	SHA256 string
	// Archive is "tar.gz", "zip", or "" / "none" for a raw binary.
	Archive string
	// Layout is "file" (default) or "dir". It is informational for Fetch (which
	// always installs a single file) and consulted by callers to choose FetchDir.
	Layout string
	// BinPath is the path of the binary inside the archive. When empty, the
	// archive must contain exactly one regular file. For FetchDir it is the entry
	// binary's path relative to the extracted opt dir.
	BinPath string
	// Mode is the octal file mode for the placed binary; defaults to 0755.
	Mode               string
	DownloadBytes      int64
	ExpandedSHA256     string
	MaxExpandedBytes   int64
	MaxEntries         int64
	RejectArchiveLinks bool
	// ScratchDir places temporary downloads and extraction under a path covered
	// by the caller's capacity admission. Whole folders and bounded fetches default
	// to the destination filesystem, a single unbounded file to the platform temp
	// directory. For a whole folder it must be on the destination filesystem.
	ScratchDir string
}

func makeFetchScratch(spec Target, destinationParent, pattern string) (string, error) {
	root := spec.ScratchDir
	if root == "" && (spec.DownloadBytes > 0 || spec.MaxExpandedBytes > 0 || spec.MaxEntries > 0) {
		root = destinationParent
		if err := os.MkdirAll(root, 0o755); err != nil {
			return "", err
		}
	}
	return os.MkdirTemp(root, pattern)
}

// A tree fetch is serialized by the caller's destination lock. Keep the
// rollback copy next to its destination even if the caller supplied a separate
// download directory. That way a retry can recover it without knowing the
// previous download directory.
type treeStage struct {
	work, publication string
}

func (s treeStage) cleanup() {
	if s.work != s.publication {
		_ = os.RemoveAll(s.work)
	}
	// Failed rollback is recoverable. Never discard the only complete copy.
	if _, err := os.Lstat(filepath.Join(s.publication, "before")); os.IsNotExist(err) {
		_ = os.RemoveAll(s.publication)
	}
}

func scratchBeside(spec Target, dest string) (treeStage, error) {
	dest = filepath.Clean(dest)
	parent, prefix := filepath.Dir(dest), "."+filepath.Base(dest)+".binaryfetch-"
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return treeStage{}, err
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return treeStage{}, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		dir := filepath.Join(parent, entry.Name())
		// A similar name alone does not make this our directory.
		marker := filepath.Join(dir, "destination")
		info, err := os.Lstat(marker)
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(filepath.Base(dest))) {
			continue
		}
		if name, err := os.ReadFile(marker); err != nil || string(name) != filepath.Base(dest) {
			continue
		}
		if _, err := os.Lstat(dest); os.IsNotExist(err) {
			previous := filepath.Join(dir, "before")
			if err := os.Rename(previous, dest); err != nil && !os.IsNotExist(err) {
				return treeStage{}, fmt.Errorf("restore previous tree from %s: %w", previous, err)
			}
		} else if err != nil {
			return treeStage{}, err
		}
		_ = os.RemoveAll(dir)
	}
	dir, err := os.MkdirTemp(parent, prefix+"*")
	if err != nil {
		return treeStage{}, err
	}
	stage := treeStage{work: dir, publication: dir}
	if err := os.WriteFile(filepath.Join(dir, "destination"), []byte(filepath.Base(dest)), 0o600); err != nil {
		stage.cleanup()
		return treeStage{}, err
	}
	if spec.ScratchDir != "" {
		work, err := os.MkdirTemp(spec.ScratchDir, "binaryfetch-*")
		if err != nil {
			stage.cleanup()
			return treeStage{}, err
		}
		stage.work = work
	}
	return stage, nil
}

// placeTree gives a finished folder its name. What had that name moves away
// whole first, so a stop in the middle never leaves a part of either there.
func placeTree(staged, dest, scratch string) error {
	before := filepath.Join(scratch, "before")
	err := os.Rename(dest, before)
	replaced := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(staged, dest); err != nil {
		if replaced {
			return errors.Join(err, os.Rename(before, dest))
		}
		return err
	}
	if replaced {
		_ = os.RemoveAll(before)
	}
	return nil
}

func targetExtractOptions(ctx context.Context, spec Target) ExtractOptions {
	return ExtractOptions{MaxExpandedBytes: spec.MaxExpandedBytes, MaxEntries: spec.MaxEntries, Context: ctx, RejectLinks: spec.RejectArchiveLinks}
}

func downloadTarget(ctx context.Context, spec Target, path string, progress ProgressFunc) error {
	if spec.DownloadBytes > 0 {
		return DownloadExact(ctx, spec, path, spec.DownloadBytes)
	}
	return downloadAuthorized(ctx, spec.URL, path, progress, spec.Authorization)
}

func extractTargetArchive(ctx context.Context, spec Target, archivePath, format, dest string) error {
	if (spec.DownloadBytes > 0 || spec.MaxExpandedBytes > 0 || spec.MaxEntries > 0) && (spec.MaxExpandedBytes <= 0 || spec.MaxEntries <= 0) {
		return fmt.Errorf("binaryfetch: bounded archive requires both max expanded bytes and max entries")
	}
	if spec.MaxExpandedBytes <= 0 || spec.MaxEntries <= 0 {
		return extractAll(archivePath, format, dest)
	}
	opts := targetExtractOptions(ctx, spec)
	if _, err := InspectArchiveBounded(archivePath, format, opts); err != nil {
		return err
	}
	_, err := ExtractArchiveBounded(archivePath, format, dest, opts)
	return err
}

// FetchTree downloads and verifies an archive, then extracts its complete
// contents into destDir. It is the generic archive primitive used by composed
// managed-service artifacts whose source tree is not itself an executable.
func FetchTree(ctx context.Context, spec Target, destDir string, onProgress ProgressFunc) error {
	if strings.TrimSpace(spec.URL) == "" {
		return fmt.Errorf("binaryfetch: tree target URL is required")
	}
	if strings.TrimSpace(spec.SHA256) == "" {
		return fmt.Errorf("binaryfetch: tree target SHA256 is required")
	}
	format := normalizeArchive(spec.Archive)
	if format == "" {
		return fmt.Errorf("binaryfetch: tree target requires a supported archive")
	}
	stage, err := scratchBeside(spec, destDir)
	if err != nil {
		return fmt.Errorf("binaryfetch: tree temp dir: %w", err)
	}
	defer stage.cleanup()
	downloadPath := filepath.Join(stage.work, "download")
	if err := downloadTarget(ctx, spec, downloadPath, onProgress); err != nil {
		return err
	}
	onProgress.emit(Progress{Stage: StageVerifying})
	if err := verifyChecksum(ctx, downloadPath, spec.SHA256); err != nil {
		return err
	}
	onProgress.emit(Progress{Stage: StageExtracting})
	stageDir := filepath.Join(stage.work, "extracted")
	if err := extractTargetArchive(ctx, spec, downloadPath, format, stageDir); err != nil {
		return err
	}
	if err := placeTree(stageDir, destDir, stage.publication); err != nil {
		return fmt.Errorf("binaryfetch: place tree: %w", err)
	}
	onProgress.emit(Progress{Stage: StageInstalling})
	return nil
}

// Stage names the phase reported through ProgressFunc.
type Stage string

const (
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageExtracting  Stage = "extracting"
	StageInstalling  Stage = "installing"
)

// Progress is a point-in-time update emitted during a Fetch.
type Progress struct {
	Stage         Stage
	BytesComplete int64
	BytesTotal    int64 // 0 when the server did not advertise Content-Length
}

// ProgressFunc receives progress updates. It may be nil.
type ProgressFunc func(Progress)

func (p ProgressFunc) emit(progress Progress) {
	if p != nil {
		p(progress)
	}
}

// HTTPClient is the client used for downloads; overridable in tests.
var HTTPClient = http.DefaultClient

// VerifyURL downloads url and verifies its complete response body against the
// expected SHA-256 without retaining the artifact. It is used for package
// managers whose install command owns extraction, while keeping the manifest's
// checksum contract meaningful before that command runs.
func VerifyURL(ctx context.Context, url, expectedSHA256 string) error {
	if strings.TrimSpace(url) == "" {
		return fmt.Errorf("binaryfetch: verification URL is required")
	}
	if strings.TrimSpace(expectedSHA256) == "" {
		return fmt.Errorf("binaryfetch: verification SHA256 is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("binaryfetch: build verification request: %w", err)
	}
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("binaryfetch: verify download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("binaryfetch: verify download %s: unexpected status %s", url, resp.Status)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, resp.Body); err != nil {
		return fmt.Errorf("binaryfetch: verify download %s: %w", url, err)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(actual, strings.TrimSpace(expectedSHA256)) {
		return fmt.Errorf("%w: got %s want %s", ErrChecksumMismatch, actual, strings.TrimSpace(expectedSHA256))
	}
	return nil
}

// Fetch downloads the target into destDir and returns the absolute path of the
// installed binary. It is context-cancelable, verifies the SHA-256, rejects HTML
// pages and truncated downloads, extracts archives, and atomically places the
// executable. destDir is created if absent.
func Fetch(ctx context.Context, spec Target, destDir string, onProgress ProgressFunc) (string, error) {
	return fetchFile(ctx, spec, destDir, onProgress, false)
}

// FetchData stages checksum-pinned non-executable data. Tiny JSON/tokenizer files
// are legitimate; the binary/weight executable guard remains unchanged in Fetch.
func FetchData(ctx context.Context, spec Target, destDir string, onProgress ProgressFunc) (string, error) {
	spec.Mode = "0644"
	return fetchFile(ctx, spec, destDir, onProgress, true)
}

func fetchFile(ctx context.Context, spec Target, destDir string, onProgress ProgressFunc, data bool) (string, error) {
	if strings.TrimSpace(spec.URL) == "" {
		return "", fmt.Errorf("binaryfetch: target URL is required")
	}
	if strings.TrimSpace(spec.SHA256) == "" {
		return "", fmt.Errorf("binaryfetch: target SHA256 is required (checksums are mandatory for executables)")
	}
	binName := strings.TrimSpace(spec.Name)
	if binName == "" {
		return "", fmt.Errorf("binaryfetch: target Name is required")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("binaryfetch: create dest dir: %w", err)
	}

	format := normalizeArchive(spec.Archive)
	if format == SingleZstdFile {
		if !data || spec.Layout != "file" || spec.BinPath != "" || !isDigest(spec.SHA256) ||
			!isDigest(spec.ExpandedSHA256) || spec.DownloadBytes <= 0 || spec.MaxExpandedBytes <= 0 || spec.MaxEntries != 1 {
			return "", fmt.Errorf("binaryfetch: zstd-file requires bounded, checksum-pinned data acquisition")
		}
	}
	tmpDir, err := makeFetchScratch(spec, destDir, "binaryfetch-*")
	if err != nil {
		return "", fmt.Errorf("binaryfetch: temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	downloadPath := filepath.Join(tmpDir, "download")
	if err := downloadTarget(ctx, spec, downloadPath, onProgress); err != nil {
		return "", err
	}

	onProgress.emit(Progress{Stage: StageVerifying})
	if err := verifyChecksum(ctx, downloadPath, spec.SHA256); err != nil {
		return "", err
	}

	// Resolve the binary bytes (raw download or extracted from archive) into a
	// staging file in tmpDir.
	staged := filepath.Join(tmpDir, "staged")
	if format == SingleZstdFile {
		onProgress.emit(Progress{Stage: StageExtracting})
		if err := extractExactZstdFile(ctx, spec, downloadPath, staged); err != nil {
			return "", err
		}
		if err := validateFetchedFile(staged, binName, data); err != nil {
			return "", err
		}
	} else if format == "" {
		// Raw binary: the download IS the binary. Guard it before placing.
		if err := validateFetchedFile(downloadPath, binName, data); err != nil {
			return "", err
		}
		staged = downloadPath
	} else {
		onProgress.emit(Progress{Stage: StageExtracting})
		if (spec.DownloadBytes > 0 || spec.MaxExpandedBytes > 0 || spec.MaxEntries > 0) && (spec.MaxExpandedBytes <= 0 || spec.MaxEntries <= 0) {
			return "", fmt.Errorf("binaryfetch: bounded archive requires both max expanded bytes and max entries")
		}
		if spec.MaxExpandedBytes > 0 && spec.MaxEntries > 0 {
			opts := targetExtractOptions(ctx, spec)
			if _, err := InspectArchiveBounded(downloadPath, format, opts); err != nil {
				return "", err
			}
		}
		if err := extractBinary(downloadPath, format, spec.BinPath, staged); err != nil {
			return "", err
		}
		if err := validateFetchedFile(staged, binName, data); err != nil {
			return "", err
		}
	}

	onProgress.emit(Progress{Stage: StageInstalling})
	finalPath := filepath.Join(destDir, binName)
	if data && spec.ScratchDir != "" && (format == "" || format == SingleZstdFile) {
		if err := os.Chmod(staged, fileMode(spec.Mode)); err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return finalPath, os.Rename(staged, finalPath)
	}
	if err := atomicPlace(staged, finalPath, fileMode(spec.Mode)); err != nil {
		return "", err
	}
	return finalPath, nil
}

// Download retrieves a non-executable provenance file into destination. It
// shares the same HTTPS-capable HTTP client and cancellation behavior as
// executable acquisition; callers must authenticate the downloaded bytes with
// VerifyProvenance before using them as trust evidence.
func Download(ctx context.Context, rawURL, destination string, onProgress ProgressFunc) error {
	if strings.TrimSpace(rawURL) == "" {
		return fmt.Errorf("binaryfetch: download URL is required")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	return download(ctx, rawURL, destination, onProgress)
}

// DownloadExact stages a checksum-pinned file in the destination's directory.
// The declared size is a hard disk-write limit. The destination must be absent.
func DownloadExact(ctx context.Context, spec Target, destination string, size int64) error {
	if size <= 0 || !isDigest(spec.SHA256) {
		return fmt.Errorf("binaryfetch: exact download requires a positive size and SHA-256")
	}
	staged, err := os.CreateTemp(filepath.Dir(destination), ".binaryfetch-exact-*")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())

	err = streamExact(ctx, spec, staged, size)
	closeErr := staged.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := verifyChecksum(ctx, staged.Name(), spec.SHA256); err != nil {
		return err
	}
	return os.Link(staged.Name(), destination)
}

// ProbeDownloadSize reads the size of an identity-encoded representation
// without downloading it. Use the result as an exact write limit and still
// authenticate the downloaded bytes with the pinned digest.
func ProbeDownloadSize(ctx context.Context, spec Target) (int64, error) {
	response, err := artifactResponse(ctx, http.MethodHead, spec.URL, spec.Authorization, "identity", func(next *http.Request, _ []*http.Request) error {
		// Hugging Face reports the size on the redirect response. The signed
		// download location may only accept GET.
		if _, ok := linkedArtifactSize(next.Response); ok {
			return http.ErrUseLastResponse
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusOK || response.StatusCode >= 300 && response.StatusCode < 400 {
		if size, ok := linkedArtifactSize(response); ok {
			return size, nil
		}
	}
	if response.StatusCode != http.StatusOK || response.ContentLength <= 0 || response.Uncompressed {
		return 0, fmt.Errorf("binaryfetch: artifact HEAD did not provide a positive download size (HTTP %d)", response.StatusCode)
	}
	return response.ContentLength, nil
}

func linkedArtifactSize(response *http.Response) (int64, bool) {
	if response == nil {
		return 0, false
	}
	size, err := strconv.ParseInt(response.Header.Get("X-Linked-Size"), 10, 64)
	return size, err == nil && size > 0
}

func streamExact(ctx context.Context, spec Target, out io.Writer, size int64) error {
	// Explicit identity prevents net/http from transparently decoding a response
	// that marks an already-compressed upstream artifact as gzip encoded.
	response, err := downloadResponseWithEncoding(ctx, spec.URL, spec.Authorization, "identity")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("binaryfetch: exact download refused with HTTP %d", response.StatusCode)
	}
	if response.Uncompressed {
		return fmt.Errorf("binaryfetch: exact download received a transparently decoded response")
	}
	if response.ContentLength >= 0 && response.ContentLength != size {
		return fmt.Errorf("binaryfetch: expected %d download bytes, got Content-Length %d", size, response.ContentLength)
	}
	if n, err := io.CopyN(out, response.Body, size); err != nil {
		return safeDownloadError(spec.Authorization, fmt.Errorf("binaryfetch: read exact download: got %d of %d bytes: %w", n, size, err))
	}
	var extra [1]byte
	n, err := io.ReadFull(response.Body, extra[:])
	if n != 0 {
		return fmt.Errorf("binaryfetch: download exceeds %d bytes", size)
	}
	if err != io.EOF {
		return safeDownloadError(spec.Authorization, fmt.Errorf("binaryfetch: verify end of exact download: %w", err))
	}
	return nil
}

// FetchDir downloads + sha256-verifies the target archive and extracts its
// ENTIRE tree into optDir (cleaning optDir first so reinstalls are idempotent).
// It validates that the entry binary at <optDir>/<spec.BinPath> exists, is not an
// HTML page, and clears the size floor, chmods it +x, and returns its absolute
// path. The archive is preserved as-is (relative paths intact); BinPath is
// resolved relative to the archive root. spec.BinPath is required.
func FetchDir(ctx context.Context, spec Target, optDir string, onProgress ProgressFunc) (string, error) {
	if strings.TrimSpace(spec.URL) == "" {
		return "", fmt.Errorf("binaryfetch: target URL is required")
	}
	if strings.TrimSpace(spec.SHA256) == "" {
		return "", fmt.Errorf("binaryfetch: target SHA256 is required (checksums are mandatory for executables)")
	}
	binPath := strings.TrimSpace(spec.BinPath)
	if binPath == "" {
		return "", fmt.Errorf("binaryfetch: target BinPath is required for a dir-layout install")
	}
	format := normalizeArchive(spec.Archive)
	if format == "" {
		return "", fmt.Errorf("binaryfetch: dir-layout install requires an archive (got none)")
	}

	stage, err := scratchBeside(spec, optDir)
	if err != nil {
		return "", fmt.Errorf("binaryfetch: temp dir: %w", err)
	}
	defer stage.cleanup()

	downloadPath := filepath.Join(stage.work, "download")
	if err := downloadTarget(ctx, spec, downloadPath, onProgress); err != nil {
		return "", err
	}

	onProgress.emit(Progress{Stage: StageVerifying})
	if err := verifyChecksum(ctx, downloadPath, spec.SHA256); err != nil {
		return "", err
	}

	onProgress.emit(Progress{Stage: StageExtracting})
	// Extract into a fresh staging dir, validate the entry binary, then swap the
	// staging dir into optDir so a failed extraction never leaves a partial opt.
	stageDir := filepath.Join(stage.work, "extracted")
	if err := extractTargetArchive(ctx, spec, downloadPath, format, stageDir); err != nil {
		return "", err
	}
	entry := filepath.Join(stageDir, filepath.Clean(binPath))
	if !strings.HasPrefix(entry, filepath.Clean(stageDir)+string(os.PathSeparator)) {
		return "", fmt.Errorf("binaryfetch: binPath %q escapes the archive root", binPath)
	}
	if info, statErr := os.Stat(entry); statErr != nil || info.IsDir() {
		return "", fmt.Errorf("%w: entry %q not found in archive", ErrNoBinaryInArchive, binPath)
	}
	if err := ValidateNotHTMLAndSized(entry, filepath.Base(binPath), 0); err != nil {
		return "", err
	}
	if err := os.Chmod(entry, fileMode(spec.Mode)); err != nil {
		return "", fmt.Errorf("binaryfetch: chmod entry binary: %w", err)
	}

	onProgress.emit(Progress{Stage: StageInstalling})
	if err := placeTree(stageDir, optDir, stage.publication); err != nil {
		return "", fmt.Errorf("binaryfetch: place opt dir: %w", err)
	}
	return filepath.Join(optDir, filepath.Clean(binPath)), nil
}

func download(ctx context.Context, url, destPath string, onProgress ProgressFunc) error {
	return downloadAuthorized(ctx, url, destPath, onProgress, nil)
}

func downloadAuthorized(ctx context.Context, url, destPath string, onProgress ProgressFunc, auth *BearerAuthorization) error {
	resp, err := downloadResponse(ctx, url, auth)
	if err != nil {
		return safeDownloadError(auth, fmt.Errorf("binaryfetch: download %s: %w", url, err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("binaryfetch: download refused with HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(destPath) //nolint:gosec // destPath is under a controlled temp dir
	if err != nil {
		return fmt.Errorf("binaryfetch: create download file: %w", err)
	}
	defer out.Close()

	total := resp.ContentLength
	onProgress.emit(Progress{Stage: StageDownloading, BytesTotal: max64(total, 0)})
	pw := &progressWriter{onProgress: onProgress, total: total}
	if _, err := io.Copy(out, io.TeeReader(resp.Body, pw)); err != nil {
		return safeDownloadError(auth, fmt.Errorf("binaryfetch: stream download: %w", err))
	}
	return nil
}

type progressWriter struct {
	onProgress ProgressFunc
	total      int64
	written    int64
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	w.written += int64(n)
	w.onProgress.emit(Progress{Stage: StageDownloading, BytesComplete: w.written, BytesTotal: max64(w.total, 0)})
	return n, nil
}

func verifyChecksum(ctx context.Context, path, want string) error {
	got, err := FileDigestContext(ctx, path)
	if err != nil {
		return fmt.Errorf("binaryfetch: hash download: %w", err)
	}
	if !strings.EqualFold(got, strings.TrimSpace(want)) {
		return fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, got, strings.ToLower(strings.TrimSpace(want)))
	}
	return nil
}

// atomicPlace copies src to a sibling temp of dst, then renames it into place so
// a concurrent reader never sees a half-written binary.
func atomicPlace(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src) //nolint:gosec // src is under a controlled temp dir
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("binaryfetch: create install temp: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return fmt.Errorf("binaryfetch: copy into place: %w", err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// Ensure the mode survives umask (OpenFile mode is masked by umask).
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("binaryfetch: chmod: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("binaryfetch: atomic rename: %w", err)
	}
	return nil
}

func fileMode(mode string) os.FileMode {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return 0o755
	}
	parsed, err := strconv.ParseUint(mode, 8, 32)
	if err != nil {
		return 0o755
	}
	return os.FileMode(parsed)
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func validateFetchedFile(path, name string, data bool) error {
	if !data {
		return ValidateNotHTMLAndSized(path, name, 0)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return fmt.Errorf("%w: data is empty", ErrTooSmall)
	}
	head, err := ReadHead(path, SniffLen)
	if err != nil {
		return err
	}
	if _, html := IsHTML(head); html {
		return ErrLooksLikeHTML
	}
	return nil
}
