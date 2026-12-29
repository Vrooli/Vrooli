package desktopcomponent

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
)

const (
	MaxPackageEntries   = 50_000
	maxPackageFileBytes = 512 << 20
	unpackTime          = 5 * time.Minute
)

// Pack writes tree as a package file and returns the entry with the facts of
// exactly those bytes. The same tree always gives the same file: times, owners
// and names of this computer are not part of a release.
func Pack(tree, archivePath string, entry Entry) (Entry, error) {
	treeSHA256, err := binaryfetch.TreeDigest(tree)
	if err != nil {
		return entry, err
	}
	archive, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return entry, err
	}
	hash := sha256.New()
	size := &countingWriter{}
	var footprint binaryfetch.ArchiveSummary
	err = writeTree(tree, io.MultiWriter(archive, hash, size), &footprint, &entry)
	if syncErr := archive.Sync(); err == nil {
		err = syncErr
	}
	if closeErr := archive.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(archivePath)
		return entry, err
	}
	entry.TreeSHA256, entry.SHA256, entry.Size = treeSHA256, hex.EncodeToString(hash.Sum(nil)), size.n
	if entry.Kind == KindApp {
		entry.ExpandedBytes, entry.Entries = footprint.ExpandedBytes, footprint.Entries
	}
	return entry, nil
}

// PackApp turns tree into an app package. The caller gives the facts a tree
// cannot know: version, publisher, release time, system and license. PackApp
// reads the rest from the app's own manifest, writes the marker into tree and
// packs it. The entry still needs its address before it can be signed.
func PackApp(tree, archivePath string, facts Entry) (Entry, error) {
	raw, err := readSmallFile(filepath.Join(tree, filepath.FromSlash(appManifestFile)))
	if err != nil {
		return facts, fmt.Errorf("read app manifest: %w", err)
	}
	var manifest struct {
		Service struct {
			Name string `json:"name"`
		} `json:"service"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return facts, fmt.Errorf("read app manifest: %w", err)
	}
	marker := filepath.Join(tree, filepath.FromSlash(repocontract.AppPackageMarker))
	if _, err := os.Lstat(marker); err == nil {
		return facts, fmt.Errorf("%s is an app package already", tree)
	}
	content, err := binaryfetch.TreeDigest(tree)
	if err != nil {
		return facts, err
	}
	entry := facts
	entry.SchemaVersion, entry.Kind, entry.StateClass, entry.Manifest = 1, KindApp, StateOwnStorage, raw
	entry.ID, entry.Owner = manifest.Service.Name, manifest.Service.Name
	encoded, err := json.MarshalIndent(entry.Marker(content), "", "  ")
	if err != nil {
		return facts, err
	}
	if err := os.WriteFile(marker, append(encoded, '\n'), 0o644); err != nil {
		return facts, err
	}
	return Pack(tree, archivePath, entry)
}

type countingWriter struct{ n int64 }

func (w *countingWriter) Write(p []byte) (int, error) { w.n += int64(len(p)); return len(p), nil }

// Both walks visit each parent before its children. As soon as any child
// appears the parent is no longer an empty leaf.
type emptyDirectories map[string]struct{}

func (empty emptyDirectories) visit(name string, dir bool) {
	delete(empty, path.Dir(name))
	if dir {
		empty[name] = struct{}{}
	}
}

func (e Entry) verifyDirectories(tree string) error {
	empty := make(emptyDirectories)
	var count int64
	if err := fs.WalkDir(os.DirFS(tree), ".", func(name string, item fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		count++
		if count > MaxPackageEntries {
			return fmt.Errorf("too many entries in the app folder")
		}
		empty.visit(name, item.IsDir())
		return nil
	}); err != nil {
		return err
	}
	if e.Desktop != nil && count != e.Entries || !slices.Equal(slices.Sorted(maps.Keys(empty)), e.EmptyDirectories) {
		return fmt.Errorf("unpacked folders differ from the package description")
	}
	return nil
}

func writeTree(tree string, out io.Writer, footprint *binaryfetch.ArchiveSummary, pkg *Entry) error {
	check := pkg.packagePaths()
	empty := make(emptyDirectories)
	gzipWriter := gzip.NewWriter(out)
	tarWriter := tar.NewWriter(gzipWriter)
	err := filepath.WalkDir(tree, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == tree {
			return walkErr
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return fmt.Errorf("a package holds only regular files and folders, not %s", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(tree, path)
		if err != nil {
			return err
		}
		header := &tar.Header{Name: filepath.ToSlash(relative), ModTime: time.Unix(0, 0).UTC(), Mode: 0o644, Typeflag: tar.TypeReg, Size: info.Size()}
		if entry.IsDir() {
			header.Typeflag, header.Mode, header.Size = tar.TypeDir, 0o755, 0
			header.Name += "/"
		} else if info.Mode()&0o111 != 0 {
			header.Mode = 0o755
		}
		if err := check(header.Name, entry.IsDir()); err != nil {
			return err
		}
		if pkg.Kind == KindApp {
			empty.visit(filepath.ToSlash(relative), entry.IsDir())
		}
		if footprint.Entries >= MaxPackageEntries || header.Size > maxPackageFileBytes || header.Size > MaxPackageBytes-footprint.ExpandedBytes {
			return fmt.Errorf("package exceeds the extraction limits")
		}
		footprint.Entries++
		footprint.ExpandedBytes += header.Size
		if err := tarWriter.WriteHeader(header); err != nil || entry.IsDir() {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(tarWriter, in)
		return err
	})
	if pkg.Kind == KindApp {
		pkg.EmptyDirectories = slices.Sorted(maps.Keys(empty))
	}
	if closeErr := tarWriter.Close(); err == nil {
		err = closeErr
	}
	if closeErr := gzipWriter.Close(); err == nil {
		err = closeErr
	}
	return err
}

// Unpack checks a package file against its entry and extracts it into dest,
// which must not exist yet. Size and fingerprint are checked before anything is
// read as an archive. Links, special files, paths that leave dest and anything
// over the limits are refused. On error the caller discards dest.
//
// The caller has verified the entry's signature.
func (e Entry) Unpack(ctx context.Context, archivePath, dest string) error {
	info, err := os.Lstat(archivePath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != e.Size || e.Size > MaxPackageBytes {
		return fmt.Errorf("package size differs from the package description")
	}
	got, err := binaryfetch.FileDigestContext(ctx, archivePath)
	if err != nil {
		return err
	}
	if got != e.SHA256 {
		return fmt.Errorf("package fingerprint differs from the package description")
	}
	limits := binaryfetch.ExtractOptions{MaxEntries: MaxPackageEntries, MaxExpandedBytes: MaxPackageBytes, MaxEntryBytes: maxPackageFileBytes, Deadline: time.Now().Add(unpackTime), RejectLinks: true, Context: ctx, ExclusiveFiles: true, CheckPath: e.packagePaths()}
	summary, err := binaryfetch.InspectArchiveBounded(archivePath, "tar.gz", limits)
	if err != nil {
		return fmt.Errorf("package refused: %w", err)
	}
	if e.ExpandedBytes != 0 && (summary.ExpandedBytes != e.ExpandedBytes || summary.Entries != e.Entries) {
		return fmt.Errorf("package footprint differs from the package description")
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		return err
	}
	limits.CheckPath = e.packagePaths()
	if _, err := binaryfetch.ExtractArchiveBounded(archivePath, "tar.gz", dest, limits); err != nil {
		return fmt.Errorf("package refused: %w", err)
	}
	tree, err := binaryfetch.TreeDigestContext(ctx, dest)
	if err != nil {
		return err
	}
	if tree != e.TreeSHA256 {
		return fmt.Errorf("unpacked files differ from the signed entry")
	}
	if e.Kind == KindApp {
		return e.VerifyAppTree(dest)
	}
	return nil
}

// packagePaths applies the destination rules on the build host as well as
// the installing host. Preserve the exact Unicode spelling that is covered by
// the tree digest. In particular, Windows stores composed and decomposed
// names separately. Never normalize two distinct files into one.
func (e Entry) packagePaths() func(string, bool) error {
	seen := make(map[string]bool)
	return func(name string, dir bool) error {
		if dir {
			name = strings.TrimSuffix(name, "/")
		}
		if err := folders.CheckPath(e.OS, name); err != nil {
			return err
		}
		key := name
		if e.OS == "windows" {
			key = strings.ToUpper(name)
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate package path %q", name)
		}
		if parent := path.Dir(key); e.Desktop != nil && parent != "." && !seen[parent] {
			return fmt.Errorf("unlisted parent for desktop package path %q", name)
		}
		seen[key] = dir
		return nil
	}
}
