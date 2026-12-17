package releaseinstall

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// createSymlink is a seam so tests can prove the unprivileged fallback.
var createSymlink = os.Symlink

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
	var absoluteSymlinks []*tar.Header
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
		if header.Typeflag == tar.TypeSymlink && isAbsoluteLink(header.Linkname) {
			copied := *header
			absoluteSymlinks = append(absoluteSymlinks, &copied)
			continue
		}
		if err := extractTarEntry(reader, header, stage); err != nil {
			return "", err
		}
	}
	for _, header := range absoluteSymlinks {
		if err := extractAbsoluteSymlink(header, stage); err != nil {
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
		resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(header.Linkname)))
		if !pathWithin(resolved, stage) {
			return fmt.Errorf("source symlink %s escapes the extraction root", header.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create source parent for symlink %s: %w", header.Name, err)
		}
		_ = os.Remove(target)
		if err := createSourceSymlink(target, filepath.FromSlash(header.Linkname)); err != nil {
			return fmt.Errorf("create source symlink %s: %w", header.Name, err)
		}
		return nil
	default:
		return fmt.Errorf("source archive entry %q has unsupported type %d", header.Name, header.Typeflag)
	}
}

func isAbsoluteLink(linkname string) bool {
	if filepath.IsAbs(linkname) || strings.HasPrefix(linkname, "/") {
		return true
	}
	// Windows drive-qualified targets (C:/ or C:\) can appear in a release
	// archive created on another host even while extracting on POSIX.
	return len(linkname) >= 3 && ((linkname[0] >= 'a' && linkname[0] <= 'z') || (linkname[0] >= 'A' && linkname[0] <= 'Z')) && linkname[1] == ':' && (linkname[2] == '/' || linkname[2] == '\\')
}

// extractAbsoluteSymlink never creates a symlink to an arbitrary host absolute
// path. Some repository symlinks historically encode absolute workspace targets
// (for example /home/<user>/Vrooli/AGENTS.md); when a suffix of that target names
// a real path inside the extracted tree, the link is rewritten as a safe
// relative link. Targets outside the tree are skipped.
func extractAbsoluteSymlink(header *tar.Header, stage string) error {
	cleanName := path.Clean(header.Name)
	if cleanName == "." || cleanName == ".." || strings.HasPrefix(cleanName, "../") || strings.HasPrefix(cleanName, "/") {
		return fmt.Errorf("source archive entry %q escapes the extraction root", header.Name)
	}
	target := filepath.Join(stage, filepath.FromSlash(cleanName))
	if !pathWithin(target, stage) {
		return fmt.Errorf("source archive entry %q escapes the extraction root", header.Name)
	}
	normalized := strings.ReplaceAll(header.Linkname, "\\", "/")
	normalized = strings.TrimPrefix(normalized, "/")
	parts := strings.Split(normalized, "/")
	for index := 0; index < len(parts); index++ {
		if parts[index] == "" || parts[index] == "." {
			continue
		}
		suffix := strings.Join(parts[index:], "/")
		candidate := filepath.Join(stage, filepath.FromSlash(suffix))
		if !pathWithin(candidate, stage) {
			continue
		}
		if _, err := os.Lstat(candidate); err != nil {
			continue
		}
		relative, err := filepath.Rel(filepath.Dir(target), candidate)
		if err != nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create source parent for symlink %s: %w", header.Name, err)
		}
		_ = os.Remove(target)
		if err := createSourceSymlink(target, relative); err != nil {
			return fmt.Errorf("create source symlink %s: %w", header.Name, err)
		}
		return nil
	}
	return nil
}

func createSourceSymlink(target, linkValue string) error {
	if err := createSymlink(linkValue, target); err == nil {
		return nil
	} else {
		// Windows symlink creation can require Developer Mode or elevation. Fall
		// back to materializing the in-tree target as a file/directory so source
		// installation remains portable for an ordinary user.
		resolved := filepath.Clean(filepath.Join(filepath.Dir(target), linkValue))
		info, statErr := os.Stat(resolved)
		if statErr != nil {
			return err
		}
		if info.IsDir() {
			return copySourceTree(resolved, target)
		}
		return copySourceFile(resolved, target, info.Mode().Perm())
	}
}

func copySourceTree(source, destination string) error {
	return filepath.WalkDir(source, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, current)
		if err != nil {
			return err
		}
		target := destination
		if relative != "." {
			target = filepath.Join(destination, relative)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, linkErr := os.Readlink(current)
			if linkErr != nil {
				return linkErr
			}
			return createSourceSymlink(target, link)
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		if entry.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return copySourceFile(current, target, info.Mode().Perm())
	})
}

func copySourceFile(source, destination string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	if mode == 0 {
		mode = 0o644
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return err
	}
	return output.Close()
}

func pathWithin(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
