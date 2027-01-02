package binaryfetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// treeDigestWorkers bounds simultaneous file opens and 64 KiB digest buffers.
const treeDigestWorkers = 4

// TreeDigest returns the deterministic digest used for executable trees. It
// hashes the sorted list `relative/path NUL entry-digest newline`; regular
// files use their content SHA-256 and safe relative symlinks use the SHA-256
// of `symlink NUL link-target`. Directory metadata is intentionally excluded
// because it is recreated by extraction. No repository metadata or git command
// is consulted.
func TreeDigest(root string) (string, error) { return TreeDigestContext(context.Background(), root) }

// TreeDigestContext preserves TreeDigest's exact ordering and symlink format.
func TreeDigestContext(ctx context.Context, root string) (string, error) {
	return treeDigestContext(ctx, root, treeDigestWorkers, FileDigestContext)
}

// TreeFile is one record of TreeDigest's canonical format: a slash-separated
// relative path with the digest of the file's content, or of a safe link.
type TreeFile struct {
	Path   string
	SHA256 string
}

// TreeFiles returns the records that TreeDigest hashes, in walk order. Keep
// them to say later which files of a tree are different.
func TreeFiles(ctx context.Context, root string) ([]TreeFile, error) {
	return treeFiles(ctx, root, treeDigestWorkers, FileDigestContext)
}

// DigestTreeFiles returns what TreeDigest returns for a tree with exactly these
// files, so a kept list can be held against a digest that is trusted.
func DigestTreeFiles(ctx context.Context, files []TreeFile) (string, error) {
	return hashTreeFiles(ctx, files)
}

func treeDigestContext(ctx context.Context, root string, workerCount int, digestFile func(context.Context, string) (string, error)) (string, error) {
	files, err := treeFiles(ctx, root, workerCount, digestFile)
	if err != nil {
		return "", err
	}
	return hashTreeFiles(ctx, files)
}

func treeFiles(ctx context.Context, root string, workerCount int, digestFile func(context.Context, string) (string, error)) ([]TreeFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type entry struct {
		path string
		sum  string
		seq  int
		err  error
	}
	var entries []*entry
	if workerCount < 1 {
		workerCount = 1
	}
	if workerCount > treeDigestWorkers {
		workerCount = treeDigestWorkers
	}
	root = filepath.Clean(root)
	if info, err := os.Lstat(root); err != nil {
		return nil, fmt.Errorf("binaryfetch: stat tree: %w", err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("binaryfetch: tree root %q is not a directory", root)
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("binaryfetch: resolve tree root: %w", err)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	jobs := make(chan *entry, workerCount)
	var workers sync.WaitGroup
	workers.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go func() {
			defer workers.Done()
			for item := range jobs {
				item.sum, item.err = digestFile(ctx, filepath.Join(root, filepath.FromSlash(item.path)))
			}
		}()
	}
	sequence := 0
	err = filepath.WalkDir(root, func(path string, dirEntry os.DirEntry, walkErr error) error {
		sequence++
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if dirEntry.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return fmt.Errorf("binaryfetch: read tree symlink %q: %w", path, err)
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return fmt.Errorf("binaryfetch: resolve tree path: %w", err)
			}
			_, err = resolveSafeSymlink(root, relative, link)
			if err != nil {
				return fmt.Errorf("binaryfetch: tree symlink %q escapes root: %w", path, err)
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("binaryfetch: tree symlink %q is dangling: %w", path, err)
			}
			actual, err := filepath.Rel(root, resolved)
			if err != nil || actual == ".." || strings.HasPrefix(actual, ".."+string(filepath.Separator)) || filepath.IsAbs(actual) {
				return fmt.Errorf("binaryfetch: tree symlink %q resolves outside root", path)
			}
			linkSum := sha256.Sum256(append([]byte("symlink\x00"), []byte(link)...))
			entries = append(entries, &entry{path: filepath.ToSlash(relative), sum: hex.EncodeToString(linkSum[:]), seq: sequence})
			return nil
		}
		if dirEntry.IsDir() {
			return nil
		}
		if !dirEntry.Type().IsRegular() {
			return fmt.Errorf("binaryfetch: tree contains non-regular file %q", path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("binaryfetch: resolve tree path: %w", err)
		}
		item := &entry{path: filepath.ToSlash(relative), seq: sequence}
		entries = append(entries, item)
		select {
		case jobs <- item:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	close(jobs)
	workers.Wait()
	if err != nil {
		// Keep WalkDir's first-error behavior relative to any earlier file digest
		// failures discovered by the workers.
		for _, item := range entries {
			if item.err != nil && item.seq < sequence {
				return nil, fmt.Errorf("binaryfetch: walk tree: %w", item.err)
			}
		}
		return nil, fmt.Errorf("binaryfetch: walk tree: %w", err)
	}
	for _, item := range entries {
		if item.err != nil {
			return nil, fmt.Errorf("binaryfetch: walk tree: %w", item.err)
		}
	}

	files := make([]TreeFile, len(entries))
	for i, item := range entries {
		files[i] = TreeFile{Path: item.path, SHA256: item.sum}
	}
	return files, nil
}

// hashTreeFiles serializes records in the canonical sorted format.
func hashTreeFiles(ctx context.Context, files []TreeFile) (string, error) {
	records := append([]TreeFile(nil), files...)
	sort.Slice(records, func(i, j int) bool { return records[i].Path < records[j].Path })
	hash := sha256.New()
	previous := ""
	for _, item := range records {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if item.Path == "" || strings.ContainsRune(item.Path, 0) || item.Path == previous {
			return "", fmt.Errorf("binaryfetch: invalid or duplicate tree leaf path")
		}
		if err := validateDigest(item.SHA256); err != nil {
			return "", err
		}
		previous = item.Path
		_, _ = io.WriteString(hash, item.Path)
		_, _ = hash.Write([]byte{0})
		_, _ = io.WriteString(hash, strings.ToLower(strings.TrimSpace(item.SHA256)))
		_, _ = io.WriteString(hash, "\n")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func validateDigest(value string) error {
	value = strings.TrimSpace(value)
	if len(value) != sha256.Size*2 {
		return fmt.Errorf("digest must be a %d-character SHA-256 value", sha256.Size*2)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return fmt.Errorf("digest is not hexadecimal: %w", err)
	}
	return nil
}
