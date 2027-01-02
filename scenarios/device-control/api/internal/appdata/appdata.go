// Package appdata provides the bounded, read-only directory listing used by
// the desktop owner to inspect a matched application's declared storage roots.
// It reports metadata only (names, sizes, modification times and whether a
// regular file begins with the SQLite header); it never returns file contents
// and never follows a symlink outside its declared root.
package appdata

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// QueryAuthorityOnDevice marks a query executed by SQLite on the target
	// device (the desktop helper or Android app sandbox), never a host copy.
	QueryAuthorityOnDevice = "on-device"
	// WriteAuthorityOnDevice marks a transactional write executed by SQLite on
	// the target device rather than by replacing files from a host snapshot.
	WriteAuthorityOnDevice = "on-device"

	DefaultLimit     = 50
	MaxLimit         = 200
	DefaultReadBytes = 64 << 10
	MaxReadBytes     = 256 << 10
	maxPathRunes     = 512
)

var (
	ErrInvalidPath = errors.New("invalid app-data path")
	ErrInvalidRoot = errors.New("invalid app-data root")
	ErrNotRegular  = errors.New("app-data path is not a regular file")
)

// Entry is one bounded listing row. Path is the resolved absolute location
// inside the declared root.
type Entry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Directory  bool      `json:"directory"`
	SizeBytes  uint64    `json:"size_bytes"`
	SQLite     bool      `json:"sqlite,omitempty"`
	ModifiedAt time.Time `json:"modified_at"`
}

// Listing is one bounded directory listing across a set of declared roots.
type Listing struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

// ValidateRelative accepts an empty path or a clean slash-separated relative
// path and rejects traversal, absolute paths, backslashes and NUL. It returns
// the canonical relative path (empty for the root).
func ValidateRelative(relative string) (string, error) {
	if relative == "" || relative == "." {
		return "", nil
	}
	if len(relative) > maxPathRunes || strings.ContainsRune(relative, 0) || strings.Contains(relative, "\\") || strings.HasPrefix(relative, "/") {
		return "", ErrInvalidPath
	}
	for _, part := range strings.Split(relative, "/") {
		if part == "" || part == "." || part == ".." {
			return "", ErrInvalidPath
		}
	}
	return relative, nil
}

// List reads at most limit entries below the selected relative path in each
// declared root. Missing roots are skipped (an app may not have created one
// yet); a missing selected subpath is reported as an error so the caller can
// distinguish "not there" from "empty". Symlinks resolving outside their root
// are skipped rather than followed.
func List(roots []string, relative string, limit int) (Listing, error) {
	relative, err := ValidateRelative(strings.TrimSpace(relative))
	if err != nil {
		return Listing{}, err
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		return Listing{}, fmt.Errorf("app-data listing limit must be at most %d", MaxLimit)
	}
	listing := Listing{Entries: make([]Entry, 0, limit)}
	foundTarget := false
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
			return Listing{}, ErrInvalidRoot
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return Listing{}, err
		}
		rootInfo, err := os.Stat(resolvedRoot)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return Listing{}, err
		}
		if !rootInfo.IsDir() {
			continue
		}
		target := resolvedRoot
		if relative != "" {
			target = filepath.Join(resolvedRoot, filepath.FromSlash(relative))
		}
		resolvedTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return Listing{}, err
		}
		if !withinRoot(resolvedRoot, resolvedTarget) {
			return Listing{}, ErrInvalidPath
		}
		targetInfo, err := os.Stat(resolvedTarget)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return Listing{}, err
		}
		if !targetInfo.IsDir() {
			return Listing{}, fmt.Errorf("%w: selected app-data path is not a directory", ErrInvalidPath)
		}
		foundTarget = true
		rows, err := os.ReadDir(resolvedTarget)
		if err != nil {
			return Listing{}, err
		}
		for _, row := range rows {
			if len(listing.Entries) >= limit {
				listing.Truncated = true
				break
			}
			entryPath := filepath.Join(resolvedTarget, row.Name())
			info, err := os.Lstat(entryPath)
			if err != nil {
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				resolved, err := filepath.EvalSymlinks(entryPath)
				if err != nil || !withinRoot(resolvedRoot, resolved) {
					continue
				}
				info, err = os.Stat(resolved)
				if err != nil {
					continue
				}
				entryPath = resolved
			}
			entry := Entry{
				Name:       row.Name(),
				Path:       entryPath,
				Directory:  info.IsDir(),
				SizeBytes:  uint64(max(info.Size(), 0)),
				ModifiedAt: info.ModTime().UTC(),
			}
			if !entry.Directory && info.Mode().IsRegular() {
				entry.SQLite = isSQLite(entryPath)
			}
			listing.Entries = append(listing.Entries, entry)
		}
		if listing.Truncated {
			break
		}
	}
	if relative != "" && !foundTarget {
		return Listing{}, os.ErrNotExist
	}
	return listing, nil
}

// File is one bounded regular-file read from an application's declared root.
// Data contains at most the requested limit; Truncated reports that the file
// is larger than the returned bytes. The path is the resolved location.
type File struct {
	Path      string
	Data      []byte
	SizeBytes uint64
	Truncated bool
}

// ReadFile reads at most limit bytes of one regular file below the declared
// roots. An empty relative path, a directory, a traversal path or a symlink
// resolving outside its declared root is refused. Missing files are reported
// as os.ErrNotExist.
func ReadFile(roots []string, relative string, limit int) (File, error) {
	relative, err := ValidateRelative(strings.TrimSpace(relative))
	if err != nil {
		return File{}, err
	}
	if relative == "" {
		return File{}, ErrInvalidPath
	}
	if limit <= 0 {
		limit = DefaultReadBytes
	}
	if limit > MaxReadBytes {
		return File{}, fmt.Errorf("app-data read limit must be at most %d bytes", MaxReadBytes)
	}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
			return File{}, ErrInvalidRoot
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return File{}, err
		}
		rootInfo, err := os.Stat(resolvedRoot)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return File{}, err
		}
		if !rootInfo.IsDir() {
			continue
		}
		target := filepath.Join(resolvedRoot, filepath.FromSlash(relative))
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return File{}, err
		}
		if !withinRoot(resolvedRoot, resolved) {
			return File{}, ErrInvalidPath
		}
		info, err := os.Stat(resolved)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return File{}, err
		}
		if !info.Mode().IsRegular() {
			return File{}, ErrNotRegular
		}
		buffer := make([]byte, limit)
		file, err := os.Open(resolved)
		if err != nil {
			return File{}, err
		}
		n, readErr := io.ReadFull(file, buffer)
		closeErr := file.Close()
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return File{}, readErr
		}
		if closeErr != nil {
			return File{}, closeErr
		}
		data := append([]byte(nil), buffer[:n]...)
		return File{
			Path: resolved, Data: data,
			SizeBytes: uint64(max(info.Size(), 0)),
			Truncated: info.Size() > int64(n),
		}, nil
	}
	return File{}, os.ErrNotExist
}

func withinRoot(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

const sqliteHeader = "SQLite format 3\x00"

func isSQLite(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	buffer := make([]byte, len(sqliteHeader))
	if _, err := io.ReadFull(file, buffer); err != nil {
		return false
	}
	return string(buffer) == sqliteHeader
}
