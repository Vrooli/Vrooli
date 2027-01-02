package ffmpeg

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/tuning"
)

// ReceiptFile records one retained payload member in the install receipt.
type ReceiptFile struct {
	Role          string `json:"role"`
	Path          string `json:"path"`
	ArchiveMember string `json:"archive_member"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"size_bytes"`
}

// InstallReceipt is the durable identity written inside the versioned managed root.
type InstallReceipt struct {
	SchemaVersion    int           `json:"schema_version"`
	ProfileID        string        `json:"profile_id"`
	ToolName         string        `json:"tool_name"`
	Version          string        `json:"version"`
	Platform         string        `json:"platform"`
	Architecture     string        `json:"architecture"`
	ArchiveSHA256    string        `json:"archive_sha256"`
	ArchiveSizeBytes int64         `json:"archive_size_bytes"`
	ArchiveFormat    string        `json:"archive_format"`
	ArchiveRoot      string        `json:"archive_root"`
	TreeSHA256       string        `json:"tree_sha256"`
	TreeBytes        int64         `json:"tree_bytes"`
	LicenseID        string        `json:"license_id"`
	LicenseSHA256    string        `json:"license_sha256"`
	LicenseSizeBytes int64         `json:"license_size_bytes"`
	SourceKind       string        `json:"source_kind"`
	Files            []ReceiptFile `json:"files"`
}

type fileSpec struct {
	Role   string
	Path   string
	Member string
	SHA256 string
	Size   int64
	Mode   os.FileMode
}

func expectedFiles(artifact Artifact) []fileSpec {
	return []fileSpec{
		{Role: "ffmpeg", Path: artifact.FFmpegPath, Member: artifact.FFmpegMember, SHA256: artifact.FFmpegSHA256, Size: artifact.FFmpegSize, Mode: 0o755},
		{Role: "ffprobe", Path: artifact.FFprobePath, Member: artifact.FFprobeMember, SHA256: artifact.FFprobeSHA256, Size: artifact.FFprobeSize, Mode: 0o755},
		{Role: "license", Path: artifact.LicensePath, Member: artifact.LicenseMember, SHA256: artifact.LicenseSHA256, Size: artifact.LicenseSize, Mode: 0o644},
		{Role: "readme", Path: artifact.ReadmePath, Member: artifact.ReadmeMember, SHA256: artifact.ReadmeSHA256, Size: artifact.ReadmeSize, Mode: 0o644},
	}
}

func newReceipt(artifact Artifact, sourceKind string) InstallReceipt {
	files := expectedFiles(artifact)
	records := make([]ReceiptFile, 0, len(files))
	for _, spec := range files {
		records = append(records, ReceiptFile{
			Role: spec.Role, Path: spec.Path, ArchiveMember: spec.Member,
			SHA256: spec.SHA256, SizeBytes: spec.Size,
		})
	}
	return InstallReceipt{
		SchemaVersion: 1, ProfileID: artifact.ProfileID, ToolName: ToolName,
		Version: artifact.Version, Platform: artifact.Platform, Architecture: artifact.Architecture,
		ArchiveSHA256: artifact.ArchiveSHA256, ArchiveSizeBytes: artifact.ArchiveSize,
		ArchiveFormat: artifact.ArchiveFormat, ArchiveRoot: artifact.ArchiveRoot,
		TreeSHA256: artifact.TreeSHA256, TreeBytes: artifact.TreeBytes,
		LicenseID: artifact.LicenseID, LicenseSHA256: artifact.LicenseSHA256,
		LicenseSizeBytes: artifact.LicenseSize, SourceKind: sourceKind, Files: records,
	}
}

func validateReceipt(receipt InstallReceipt, artifact Artifact) error {
	if receipt.SchemaVersion != 1 || receipt.ProfileID != artifact.ProfileID ||
		receipt.ToolName != ToolName || receipt.Version != artifact.Version ||
		receipt.Platform != artifact.Platform || receipt.Architecture != artifact.Architecture ||
		receipt.ArchiveSHA256 != artifact.ArchiveSHA256 || receipt.ArchiveSizeBytes != artifact.ArchiveSize ||
		receipt.ArchiveFormat != artifact.ArchiveFormat || receipt.ArchiveRoot != artifact.ArchiveRoot ||
		receipt.TreeSHA256 != artifact.TreeSHA256 || receipt.TreeBytes != artifact.TreeBytes ||
		receipt.LicenseID != artifact.LicenseID || receipt.LicenseSHA256 != artifact.LicenseSHA256 ||
		receipt.LicenseSizeBytes != artifact.LicenseSize ||
		(receipt.SourceKind != string(SourceHTTPS) && receipt.SourceKind != string(SourceLocalZip)) {
		return errors.New("receipt identity differs from the pinned ffmpeg portable profile")
	}
	expected := newReceipt(artifact, receipt.SourceKind).Files
	if len(receipt.Files) != len(expected) {
		return errors.New("receipt payload file list differs from the pinned profile")
	}
	for index := range expected {
		if receipt.Files[index] != expected[index] {
			return fmt.Errorf("receipt payload member %q differs from the pinned profile", expected[index].Path)
		}
	}
	return nil
}

func writeReceipt(path string, receipt InstallReceipt) error {
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return fmt.Errorf("encode ffmpeg portable receipt: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, tuning.PermSecret)
	if err != nil {
		return fmt.Errorf("create ffmpeg portable receipt: %w", err)
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		return fmt.Errorf("write ffmpeg portable receipt: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync ffmpeg portable receipt: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close ffmpeg portable receipt: %w", err)
	}
	return nil
}

func verifyInstalledRoot(ctx context.Context, root string, artifact Artifact) error {
	info, err := os.Lstat(root)
	if err != nil {
		return fmt.Errorf("inspect managed root: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("managed root is not a regular directory")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("read managed root: %w", err)
	}
	if len(entries) != 2 {
		return errors.New("managed root contains unexpected entries")
	}
	names := map[string]bool{}
	for _, entry := range entries {
		names[entry.Name()] = true
	}
	if !names["payload"] || !names["receipt.json"] {
		return errors.New("managed root is missing the payload or receipt")
	}
	if err := verifyReceiptFile(filepath.Join(root, "receipt.json"), artifact); err != nil {
		return err
	}
	return verifyPayload(ctx, filepath.Join(root, "payload"), artifact)
}

func verifyReceiptFile(path string, artifact Artifact) error {
	receiptInfo, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect managed receipt: %w", err)
	}
	if receiptInfo.Mode()&os.ModeSymlink != 0 || !receiptInfo.Mode().IsRegular() || receiptInfo.Size() > 1<<20 {
		return errors.New("managed receipt is not a bounded regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read managed receipt: %w", err)
	}
	var receipt InstallReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return errors.New("managed receipt is not valid JSON")
	}
	return validateReceipt(receipt, artifact)
}

func verifyPayload(ctx context.Context, payload string, artifact Artifact) error {
	info, err := os.Lstat(payload)
	if err != nil {
		return fmt.Errorf("inspect managed payload: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("managed payload is not a regular directory")
	}
	specs := expectedFiles(artifact)
	allowedDirs := map[string]bool{
		payload:                       true,
		filepath.Join(payload, "bin"): true,
	}
	allowedFiles := make(map[string]fileSpec, len(specs))
	for _, spec := range specs {
		allowedFiles[filepath.Join(payload, filepath.FromSlash(spec.Path))] = spec
	}
	seen := make(map[string]bool, len(specs))
	var totalBytes int64
	err = filepath.WalkDir(payload, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == payload {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("managed payload contains a symlink: %s", path)
		}
		if info.IsDir() {
			if !allowedDirs[path] {
				return fmt.Errorf("managed payload contains an unexpected directory: %s", path)
			}
			return nil
		}
		spec, ok := allowedFiles[path]
		if !ok {
			return fmt.Errorf("managed payload contains an unexpected file: %s", path)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("managed payload member is not a regular file: %s", path)
		}
		if info.Size() != spec.Size {
			return fmt.Errorf("managed payload member %s length %d differs from pinned %d", path, info.Size(), spec.Size)
		}
		seen[path] = true
		totalBytes += info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	if len(seen) != len(specs) {
		return errors.New("managed payload is missing one or more pinned members")
	}
	if totalBytes != artifact.TreeBytes {
		return fmt.Errorf("managed payload total length %d differs from pinned %d", totalBytes, artifact.TreeBytes)
	}
	digest, err := binaryfetch.TreeDigestContext(ctx, payload)
	if err != nil {
		return fmt.Errorf("digest managed payload: %w", err)
	}
	if digest != artifact.TreeSHA256 {
		return fmt.Errorf("managed payload tree digest %s differs from pinned %s", digest, artifact.TreeSHA256)
	}
	return nil
}

func verifyPinnedFile(ctx context.Context, path string, expectedSize int64, expectedSHA string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect pinned file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("pinned file must be a regular file")
	}
	if info.Size() != expectedSize {
		return fmt.Errorf("pinned file length %d differs from expected %d", info.Size(), expectedSize)
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open pinned file: %w", err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat opened pinned file: %w", err)
	}
	if !os.SameFile(info, opened) {
		return errors.New("pinned file changed while opening")
	}
	hash := sha256.New()
	written, err := copyWithLimit(ctx, hash, file, expectedSize+1)
	if err != nil {
		return fmt.Errorf("hash pinned file: %w", err)
	}
	if written != expectedSize {
		return fmt.Errorf("pinned file length %d differs from expected %d", written, expectedSize)
	}
	if hex.EncodeToString(hash.Sum(nil)) != expectedSHA {
		return errors.New("pinned file digest differs from the pinned SHA-256")
	}
	return nil
}

func verifyArchiveFile(ctx context.Context, path string, expectedSize int64, expectedSHA string) error {
	if err := verifyPinnedFile(ctx, path, expectedSize, expectedSHA); err != nil {
		return fmt.Errorf("archive source: %w", err)
	}
	return nil
}

func safeArchiveCheck(root string) func(string, bool) error {
	seen := make(map[string]struct{})
	prefix := root + "/"
	return func(name string, directory bool) error {
		if name == "" || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") || strings.Contains(name, ":") {
			return fmt.Errorf("unsafe archive path %q", name)
		}
		if strings.HasPrefix(name, "/") {
			return fmt.Errorf("archive path %q is absolute", name)
		}
		cleaned := name
		if directory {
			cleaned = strings.TrimSuffix(cleaned, "/")
		}
		if cleaned != root && !strings.HasPrefix(cleaned, prefix) {
			return fmt.Errorf("archive path %q escapes the pinned archive root", name)
		}
		for _, part := range strings.Split(cleaned, "/") {
			if part == "" || part == "." || part == ".." {
				return fmt.Errorf("archive path %q is not a safe relative path", name)
			}
		}
		if _, duplicate := seen[cleaned]; duplicate {
			return fmt.Errorf("archive contains a duplicate path %q", name)
		}
		seen[cleaned] = struct{}{}
		return nil
	}
}

func archiveOptions(ctx context.Context, artifact Artifact) binaryfetch.ExtractOptions {
	return binaryfetch.ExtractOptions{
		MaxEntries: artifact.ArchiveEntries, MaxExpandedBytes: artifact.ArchiveExpandedBytes,
		MaxEntryBytes: artifact.ArchiveMaxEntryBytes,
		Deadline:      time.Now().Add(15 * time.Minute), Context: ctx,
		RejectLinks: true, CheckPath: safeArchiveCheck(artifact.ArchiveRoot),
	}
}

func inspectArchive(ctx context.Context, path string, artifact Artifact) (binaryfetch.ArchiveSummary, error) {
	summary, err := binaryfetch.InspectArchiveBounded(path, artifact.ArchiveFormat, archiveOptions(ctx, artifact))
	if err != nil {
		return summary, err
	}
	if summary.Entries != artifact.ArchiveEntries || summary.Files != artifact.ArchiveFiles ||
		summary.Directories != artifact.ArchiveDirectories || summary.ExpandedBytes != artifact.ArchiveExpandedBytes ||
		summary.Symlinks != 0 || summary.Hardlinks != 0 {
		return summary, fmt.Errorf("archive summary differs from the pinned identity: entries=%d files=%d directories=%d expanded=%d symlinks=%d hardlinks=%d",
			summary.Entries, summary.Files, summary.Directories, summary.ExpandedBytes, summary.Symlinks, summary.Hardlinks)
	}
	return summary, nil
}

func extractSelected(ctx context.Context, archivePath, payloadDir string, artifact Artifact) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open ffmpeg archive: %w", err)
	}
	defer reader.Close()
	specs := expectedFiles(artifact)
	expected := make(map[string]fileSpec, len(specs))
	for _, spec := range specs {
		expected[spec.Member] = spec
	}
	found := make(map[string]int, len(specs))
	for _, entry := range reader.File {
		spec, ok := expected[entry.Name]
		if !ok {
			continue
		}
		found[entry.Name]++
		if found[entry.Name] != 1 {
			return fmt.Errorf("ffmpeg archive contains duplicate member %q", entry.Name)
		}
		if entry.Flags&0x1 != 0 {
			return fmt.Errorf("ffmpeg archive member %q is encrypted", entry.Name)
		}
		if entry.FileInfo().IsDir() || entry.Mode()&os.ModeSymlink != 0 || entry.Mode()&os.ModeType&^os.ModeDir != 0 {
			return fmt.Errorf("ffmpeg archive member %q is not a regular file", entry.Name)
		}
		if entry.UncompressedSize64 != uint64(spec.Size) {
			return fmt.Errorf("ffmpeg archive member %q length %d differs from pinned %d", entry.Name, entry.UncompressedSize64, spec.Size)
		}
		dest := filepath.Join(payloadDir, filepath.FromSlash(spec.Path))
		relative, err := filepath.Rel(payloadDir, dest)
		if err != nil || relative == "." || relative == ".." || filepath.IsAbs(relative) || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return fmt.Errorf("selected payload path %q escapes its payload root", spec.Path)
		}
		if err := os.MkdirAll(filepath.Dir(dest), tuning.PermDir); err != nil {
			return fmt.Errorf("create ffmpeg payload directory: %w", err)
		}
		source, err := entry.Open()
		if err != nil {
			return fmt.Errorf("open ffmpeg archive member %q: %w", entry.Name, err)
		}
		file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, spec.Mode)
		if err != nil {
			_ = source.Close()
			return fmt.Errorf("create ffmpeg payload member %q: %w", spec.Path, err)
		}
		hash := sha256.New()
		written, copyErr := copyWithLimit(ctx, io.MultiWriter(file, hash), source, spec.Size+1)
		closeFileErr := file.Close()
		closeSourceErr := source.Close()
		if copyErr != nil {
			return fmt.Errorf("extract ffmpeg archive member %q: %w", entry.Name, copyErr)
		}
		if closeFileErr != nil {
			return fmt.Errorf("close ffmpeg payload member %q: %w", spec.Path, closeFileErr)
		}
		if closeSourceErr != nil {
			return fmt.Errorf("close ffmpeg archive member %q: %w", entry.Name, closeSourceErr)
		}
		if written != spec.Size {
			return fmt.Errorf("extracted ffmpeg member %q length %d differs from pinned %d", entry.Name, written, spec.Size)
		}
		if hex.EncodeToString(hash.Sum(nil)) != spec.SHA256 {
			return fmt.Errorf("extracted ffmpeg member %q digest differs from pinned", entry.Name)
		}
	}
	for member := range expected {
		if found[member] != 1 {
			return fmt.Errorf("ffmpeg archive is missing pinned member %q", member)
		}
	}
	return nil
}

// removeExactInstalledRoot removes only the exact pinned files and the current
// receipt from a fully verified installed root. It never recurses: any extra,
// modified, linked, or concurrently added entry is preserved and causes an error.
func removeExactInstalledRoot(ctx context.Context, root string, artifact Artifact) error {
	if err := verifyInstalledRoot(ctx, root, artifact); err != nil {
		return fmt.Errorf("%w: refusing removal of unverified root: %v", ErrDrift, err)
	}
	for _, spec := range expectedFiles(artifact) {
		path := filepath.Join(root, "payload", filepath.FromSlash(spec.Path))
		if err := verifyPinnedFile(ctx, path, spec.Size, spec.SHA256); err != nil {
			return fmt.Errorf("%w: pinned file changed before removal: %v", ErrDrift, err)
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove exact pinned file %s: %w", path, err)
		}
	}
	receiptPath := filepath.Join(root, "receipt.json")
	if err := verifyReceiptFile(receiptPath, artifact); err != nil {
		return fmt.Errorf("%w: receipt changed before removal: %v", ErrDrift, err)
	}
	if err := os.Remove(receiptPath); err != nil {
		return fmt.Errorf("remove managed receipt: %w", err)
	}
	for _, dir := range []string{
		filepath.Join(root, "payload", "bin"),
		filepath.Join(root, "payload"),
		root,
	} {
		if err := os.Remove(dir); err != nil {
			return fmt.Errorf("remove empty managed directory %s: %w", dir, err)
		}
	}
	return nil
}
