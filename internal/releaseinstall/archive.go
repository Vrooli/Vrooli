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

var errMissingSourceLinkTarget = errors.New("source link target is absent")

type sourceLink struct {
	name   string
	target string
}

// extractSourceArchive extracts the authenticated Vrooli source tar.gz into
// stage and returns the archive's top-level Vrooli directory. Only that
// directory is published, so links must stay within it after the move.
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
	root := filepath.Join(stage, "Vrooli")
	var links []sourceLink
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
		clean := path.Clean(header.Name)
		target := filepath.Join(stage, filepath.FromSlash(clean))
		if !filepath.IsLocal(filepath.FromSlash(clean)) || !pathWithin(target, root) {
			return "", fmt.Errorf("source archive entry %q escapes the extraction root", header.Name)
		}
		if header.Typeflag == tar.TypeSymlink {
			// Reserve every parent as a real directory before creating any
			// links. A later entry must never write through an earlier link.
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return "", err
			}
			links = append(links, sourceLink{target, header.Linkname})
			continue
		}
		if err := extractTarEntry(reader, header, target); err != nil {
			return "", err
		}
	}
	if err := extractSourceLinks(root, links); err != nil {
		return "", err
	}
	if info, err := os.Stat(filepath.Join(root, "go.mod")); err != nil || info.IsDir() {
		return "", errors.New("authenticated Vrooli source archive has no Vrooli/go.mod root")
	}
	return root, nil
}

func extractTarEntry(reader io.Reader, header *tar.Header, target string) error {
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
	default:
		return fmt.Errorf("source archive entry %q has unsupported type %d", header.Name, header.Typeflag)
	}
}

// Windows must distinguish file and directory links. Without symlink
// privilege the target also has to be available for copying, even when
// it is itself a link appearing later in the archive.
func extractSourceLinks(root string, links []sourceLink) error {
	for len(links) > 0 {
		pending := links[:0]
		for _, link := range links {
			value := filepath.Clean(filepath.FromSlash(link.target))
			if isAbsoluteLink(link.target) {
				value = remapAbsoluteLink(root, link)
				if value == "" {
					continue
				}
			}
			if filepath.VolumeName(value) != "" || !pathWithin(filepath.Join(filepath.Dir(link.name), value), root) {
				return fmt.Errorf("source symlink %s escapes the extraction root", link.name)
			}
			err := createSourceSymlink(link.name, value)
			if errors.Is(err, errMissingSourceLinkTarget) {
				pending = append(pending, link)
			} else if err != nil {
				return fmt.Errorf("create source symlink %s: %w", link.name, err)
			}
		}
		if len(pending) == len(links) {
			// Only dangling links remain, e.g. to a generated CLI. Preserve
			// them on systems with symlinks, never invent a substitute file.
			break
		}
		links = pending
	}
	return nil
}

func isAbsoluteLink(linkname string) bool {
	if filepath.IsAbs(linkname) || strings.HasPrefix(linkname, "/") || strings.HasPrefix(linkname, "\\") {
		return true
	}
	// Windows drive-qualified targets (C:/ or C:\) can appear in a release
	// archive created on another host even while extracting on POSIX.
	return len(linkname) >= 3 && ((linkname[0] >= 'a' && linkname[0] <= 'z') || (linkname[0] >= 'A' && linkname[0] <= 'Z')) && linkname[1] == ':' && (linkname[2] == '/' || linkname[2] == '\\')
}

// remapAbsoluteLink never creates a symlink to an arbitrary host absolute
// path. Some repository symlinks historically encode absolute workspace targets
// (for example /home/<user>/Vrooli/AGENTS.md); when a suffix of that target names
// a real path inside the extracted tree, the link is rewritten as a safe
// relative link. Targets outside the tree are skipped.
func remapAbsoluteLink(root string, link sourceLink) string {
	normalized := strings.ReplaceAll(link.target, "\\", "/")
	parts := strings.Split(normalized, "/")
	for index, part := range parts {
		if part != "Vrooli" {
			continue
		}
		candidate := filepath.Join(root, filepath.FromSlash(strings.Join(parts[index+1:], "/")))
		if !pathWithin(candidate, root) {
			continue
		}
		if _, err := os.Lstat(candidate); err != nil {
			continue
		}
		if relative, err := filepath.Rel(filepath.Dir(link.name), candidate); err == nil {
			return relative
		}
	}
	return ""
}

func createSourceSymlink(target, linkValue string) error {
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("refusing to replace source entry %s", target)
	}
	if err := createSymlink(linkValue, target); err == nil {
		return nil
	} else {
		// Windows symlink creation can require Developer Mode or elevation. Fall
		// back to materializing the in-tree target as a file/directory so source
		// installation remains portable for an ordinary user.
		resolved := filepath.Clean(filepath.Join(filepath.Dir(target), linkValue))
		info, statErr := os.Stat(resolved)
		if errors.Is(statErr, fs.ErrNotExist) {
			return errMissingSourceLinkTarget
		}
		if statErr != nil {
			return statErr
		}
		if info.IsDir() {
			if pathWithin(target, resolved) {
				return fmt.Errorf("cannot copy %s into itself", resolved)
			}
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
			// The directory copy may have moved the link to a different depth.
			value, err := filepath.Rel(filepath.Dir(target), filepath.Join(filepath.Dir(current), link))
			if err != nil {
				return err
			}
			return createSourceSymlink(target, value)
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
