package releaseinstall

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// extractSourceArchive extracts the authenticated Vrooli source tar.gz into
// stage and returns the archive's top-level Vrooli directory. Entry names and
// symlink targets are confined to stage.
func extractSourceArchive(archivePath, stage string) (string, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return "", fmt.Errorf("open source archive: %w", err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return "", fmt.Errorf("read source archive: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read source archive entry: %w", err)
		}
		if header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if err := extractTarEntry(reader, header, stage); err != nil {
			return "", err
		}
	}
	root := filepath.Join(stage, "Vrooli")
	if info, err := os.Stat(filepath.Join(root, "go.mod")); err != nil || info.IsDir() {
		return "", errors.New("authenticated Vrooli source archive has no Vrooli/go.mod root")
	}
	return root, nil
}

func extractTarEntry(reader io.Reader, header *tar.Header, stage string) error {
	clean := path.Clean(header.Name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return fmt.Errorf("source archive entry %q escapes the extraction root", header.Name)
	}
	target := filepath.Join(stage, filepath.FromSlash(clean))
	if !pathWithin(target, stage) {
		return fmt.Errorf("source archive entry %q escapes the extraction root", header.Name)
	}
	switch header.Typeflag {
	case tar.TypeDir:
		if err := os.MkdirAll(target, 0o755); err != nil {
			return fmt.Errorf("create source directory %s: %w", header.Name, err)
		}
		return nil
	case tar.TypeReg, tar.TypeRegA:
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create source parent for %s: %w", header.Name, err)
		}
		mode := header.FileInfo().Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return fmt.Errorf("create source file %s: %w", header.Name, err)
		}
		if _, err := io.Copy(out, reader); err != nil {
			out.Close()
			return fmt.Errorf("write source file %s: %w", header.Name, err)
		}
		if err := out.Close(); err != nil {
			return fmt.Errorf("close source file %s: %w", header.Name, err)
		}
		return nil
	case tar.TypeSymlink:
		if filepath.IsAbs(header.Linkname) || strings.HasPrefix(header.Linkname, "/") {
			return fmt.Errorf("source symlink %s has an absolute target", header.Name)
		}
		resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(header.Linkname)))
		if !pathWithin(resolved, stage) {
			return fmt.Errorf("source symlink %s escapes the extraction root", header.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create source parent for symlink %s: %w", header.Name, err)
		}
		_ = os.Remove(target)
		if err := os.Symlink(filepath.FromSlash(header.Linkname), target); err != nil {
			return fmt.Errorf("create source symlink %s: %w", header.Name, err)
		}
		return nil
	default:
		return fmt.Errorf("source archive entry %q has unsupported type %d", header.Name, header.Typeflag)
	}
}

func pathWithin(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
