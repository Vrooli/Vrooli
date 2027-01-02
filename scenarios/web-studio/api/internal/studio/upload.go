package studio

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
)

const (
	maxUploadFiles = 10000
	maxUploadBytes = 512 << 20
)

// AddVersionFromUpload registers an exact version snapshot from an uploaded
// zip archive, HTML file or image. The archive is extracted into a temporary
// directory under the scenario data root, safely bounds-checked, then handed to
// the same AddVersion snapshot/hash path as host-path registrations.
func (s *Studio) AddVersionFromUpload(ctx context.Context, workID, filename string, data []byte, entry, label, notes, author string) (Version, error) {
	if strings.TrimSpace(workID) == "" {
		return Version{}, fmt.Errorf("work id is required")
	}
	if len(data) == 0 {
		return Version{}, fmt.Errorf("uploaded file is empty")
	}
	if len(data) > maxUploadBytes {
		return Version{}, fmt.Errorf("upload exceeds the %d MiB snapshot limit", maxUploadBytes>>20)
	}
	if _, err := s.GetWork(ctx, workID); err != nil {
		return Version{}, err
	}
	base := filepath.Base(strings.TrimSpace(filename))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return Version{}, fmt.Errorf("uploaded filename is required")
	}
	ext := strings.ToLower(filepath.Ext(base))
	tmpParent := filepath.Join(s.dataDir, ".tmp")
	if err := storage.EnsureDirectory(tmpParent, 0o700); err != nil {
		return Version{}, err
	}
	tmpRoot, err := storage.CreateTempDir(tmpParent, "upload-")
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = storage.RemoveTree(tmpRoot) }()
	root := tmpRoot
	if ext == ".zip" {
		root, err = extractZipArchive(tmpRoot, data)
		if err != nil {
			return Version{}, err
		}
		root = pickArchiveRoot(root, entry)
	} else {
		safeName := slugify(strings.TrimSuffix(base, filepath.Ext(base))) + ext
		if ext == "" {
			safeName = slugify(base)
		}
		if err := storage.WriteFileAtomic(filepath.Join(tmpRoot, safeName), data, 0o600); err != nil {
			return Version{}, err
		}
		if strings.TrimSpace(entry) == "" {
			entry = safeName
		}
	}
	if entry != "" {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(entry))); err != nil {
			return Version{}, fmt.Errorf("entry %q not found in uploaded archive", entry)
		}
	}
	return s.AddVersion(ctx, AddVersionInput{WorkID: workID, Path: root, Entry: entry, Label: label, Notes: notes, Author: author})
}

func extractZipArchive(destRoot string, data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("invalid zip archive: %w", err)
	}
	var files int
	var total int64
	for _, f := range zr.File {
		name := strings.TrimPrefix(f.Name, "./")
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		clean := path.Clean(name)
		if clean == "." {
			continue
		}
		if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
			return "", fmt.Errorf("archive entry escapes the upload root: %q", f.Name)
		}
		if strings.HasPrefix(clean, "__MACOSX/") || path.Base(clean) == ".DS_Store" || path.Base(clean) == "Thumbs.db" {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("archive symlinks are not allowed: %q", f.Name)
		}
		files++
		if files > maxUploadFiles {
			return "", fmt.Errorf("archive contains more than %d files", maxUploadFiles)
		}
		if f.UncompressedSize64 > uint64(maxUploadBytes) {
			return "", fmt.Errorf("archive entry %q exceeds the upload limit", f.Name)
		}
		target, ok := safeJoin(destRoot, filepath.ToSlash(clean))
		if !ok {
			return "", fmt.Errorf("invalid archive entry path %q", f.Name)
		}
		if err := storage.EnsureDirectory(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := storage.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			rc.Close()
			return "", err
		}
		bw := &boundedFileWriter{file: out, remaining: int64(maxUploadBytes) - total + 1}
		written, copyErr := io.Copy(bw, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		total += written
		if total > int64(maxUploadBytes) {
			return "", fmt.Errorf("archive expands beyond the %d MiB snapshot limit", maxUploadBytes>>20)
		}
	}
	if files == 0 {
		return "", fmt.Errorf("archive is empty")
	}
	return destRoot, nil
}

type boundedFileWriter struct {
	file      *os.File
	remaining int64
}

func (bw *boundedFileWriter) Write(p []byte) (int, error) {
	if bw.remaining <= 0 {
		return 0, fmt.Errorf("archive expands beyond the snapshot limit")
	}
	if int64(len(p)) > bw.remaining {
		p = p[:bw.remaining]
	}
	n, err := bw.file.Write(p)
	bw.remaining -= int64(n)
	return n, err
}

func pickArchiveRoot(extractRoot, entry string) string {
	candidate := extractRoot
	entries, err := os.ReadDir(extractRoot)
	if err != nil {
		return extractRoot
	}
	var topDirs, topFiles []string
	for _, e := range entries {
		if e.IsDir() {
			topDirs = append(topDirs, e.Name())
		} else {
			topFiles = append(topFiles, e.Name())
		}
	}
	if len(topDirs) == 1 && len(topFiles) == 0 {
		candidate = filepath.Join(extractRoot, topDirs[0])
	}
	if entry != "" {
		if _, err := os.Stat(filepath.Join(extractRoot, filepath.FromSlash(entry))); err == nil {
			return extractRoot
		}
		if _, err := os.Stat(filepath.Join(candidate, filepath.FromSlash(entry))); err == nil {
			return candidate
		}
	}
	return candidate
}
