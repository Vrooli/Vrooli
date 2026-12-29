package storage

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// DefaultDirPerm is used when creating storage directories.
	DefaultDirPerm os.FileMode = 0o755
	// DefaultFilePerm is used for regular storage files.
	DefaultFilePerm os.FileMode = 0o644
	// SecretFilePerm is used for secret-bearing files.
	SecretFilePerm os.FileMode = 0o600
)

// Internal filesystem seams for deterministic failure-path tests.
// Keep package-private to avoid API surface expansion.
var (
	mkdirAllFn   = os.MkdirAll
	createTempFn = os.CreateTemp
	chmodFn      = os.Chmod
	renameFn     = os.Rename
	removeFn     = os.Remove
	writeFn      = func(f *os.File, b []byte) (int, error) { return f.Write(b) }
	syncFn       = func(f *os.File) error { return f.Sync() }
	closeFn      = func(f *os.File) error { return f.Close() }
)

// EnsureClassDir creates class directory if missing and returns its absolute path.
//
// When perm is 0, DefaultDirPerm is used.
func EnsureClassDir(r *Resolver, opts Options, class Class, perm os.FileMode) (string, error) {
	paths, err := r.Resolve(opts)
	if err != nil {
		return "", err
	}
	p, err := paths.ForClass(class)
	if err != nil {
		return "", err
	}
	if perm == 0 {
		perm = DefaultDirPerm
	}
	if class == ClassCredential {
		perm = 0o700
	}
	if err := mkdirAllFn(p, perm); err != nil {
		return "", &Error{Kind: ErrIO, Message: "create class directory", Details: p, Err: err}
	}
	if class == ClassCredential {
		if err := secureCredentialDir(p); err != nil {
			return "", err
		}
	}
	return p, nil
}

// EnsureAllDirs creates all class directories for scenario and returns resolved Paths.
//
// When perm is 0, DefaultDirPerm is used.
func EnsureAllDirs(r *Resolver, opts Options, perm os.FileMode) (Paths, error) {
	paths, err := r.Resolve(opts)
	if err != nil {
		return Paths{}, err
	}
	if perm == 0 {
		perm = DefaultDirPerm
	}
	for _, entry := range []struct {
		path string
		perm os.FileMode
	}{{paths.ConfigDir, perm}, {paths.DataDir, perm}, {paths.CredentialDir, 0o700}, {paths.CacheDir, perm}, {paths.LogsDir, perm}, {paths.StateDir, perm}} {
		if err := mkdirAllFn(entry.path, entry.perm); err != nil {
			return Paths{}, &Error{Kind: ErrIO, Message: "create storage directory", Details: entry.path, Err: err}
		}
		if entry.path == paths.CredentialDir {
			if err := secureCredentialDir(entry.path); err != nil {
				return Paths{}, err
			}
		}
	}
	return paths, nil
}

func secureCredentialDir(path string) error {
	classRoot := filepath.Dir(filepath.Dir(path))
	for candidate := path; ; candidate = filepath.Dir(candidate) {
		if err := chmodFn(candidate, 0o700); err != nil {
			return &Error{Kind: ErrIO, Message: "secure credential class directory", Details: candidate, Err: err}
		}
		if candidate == classRoot {
			return nil
		}
		rel, err := filepath.Rel(classRoot, candidate)
		if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return &Error{Kind: ErrInvalidInput, Message: "credential directory escaped its class root", Details: candidate}
		}
	}
}

// EnsureCredentialDir creates the owner-scoped private credential-artifact
// directory with mode 0700, independent of the caller's general storage mode.
func EnsureCredentialDir(r *Resolver, opts Options) (string, error) {
	return EnsureClassDir(r, opts, ClassCredential, 0o700)
}

// WriteFileAtomic writes a file atomically by writing to a temp file in the same
// directory and renaming it into place.
//
// Semantics:
//   - parent directory is created if needed
//   - temp file is fsync'd before rename
//   - target file permissions are set before rename
//
// When perm is 0, DefaultFilePerm is used.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := mkdirAllFn(dir, DefaultDirPerm); err != nil {
		return &Error{Kind: ErrIO, Message: "create parent directory", Details: dir, Err: err}
	}
	if perm == 0 {
		perm = DefaultFilePerm
	}

	tmp, err := createTempFn(dir, ".tmp-*")
	if err != nil {
		return &Error{Kind: ErrIO, Message: "create temp file", Details: path, Err: err}
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = closeFn(tmp)
		_ = removeFn(tmpPath)
	}

	if _, err := writeFn(tmp, data); err != nil {
		cleanup()
		return &Error{Kind: ErrIO, Message: "write temp file", Details: path, Err: err}
	}
	if err := syncFn(tmp); err != nil {
		cleanup()
		return &Error{Kind: ErrIO, Message: "sync temp file", Details: path, Err: err}
	}
	if err := closeFn(tmp); err != nil {
		cleanup()
		return &Error{Kind: ErrIO, Message: "close temp file", Details: path, Err: err}
	}
	if err := chmodFn(tmpPath, perm); err != nil {
		cleanup()
		return &Error{Kind: ErrIO, Message: "chmod temp file", Details: path, Err: err}
	}
	if err := renameFn(tmpPath, path); err != nil {
		cleanup()
		return &Error{Kind: ErrIO, Message: "rename temp file", Details: path, Err: err}
	}
	return nil
}

// WriteReaderAtomic copies a stream to a file atomically without buffering the
// complete value in memory. The temporary file is created beside the target,
// synced before publication, and the containing directory is synced after the
// rename. The caller retains ownership of src.
func WriteReaderAtomic(path string, src io.Reader, perm os.FileMode) (int64, error) {
	if src == nil {
		return 0, &Error{Kind: ErrInvalidInput, Message: "write stream atomically", Details: path, Err: fmt.Errorf("source reader is required")}
	}
	dir := filepath.Dir(path)
	if err := mkdirAllFn(dir, DefaultDirPerm); err != nil {
		return 0, &Error{Kind: ErrIO, Message: "create parent directory", Details: dir, Err: err}
	}
	if perm == 0 {
		perm = DefaultFilePerm
	}
	tmp, err := createTempFn(dir, ".tmp-*")
	if err != nil {
		return 0, &Error{Kind: ErrIO, Message: "create temp file", Details: path, Err: err}
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = closeFn(tmp)
		_ = removeFn(tmpPath)
	}
	n, err := io.Copy(tmp, src)
	if err != nil {
		cleanup()
		return n, &Error{Kind: ErrIO, Message: "copy stream to temp file", Details: path, Err: err}
	}
	if err := chmodFn(tmpPath, perm); err != nil {
		cleanup()
		return n, &Error{Kind: ErrIO, Message: "chmod temp file", Details: path, Err: err}
	}
	if err := syncFn(tmp); err != nil {
		cleanup()
		return n, &Error{Kind: ErrIO, Message: "sync temp file", Details: path, Err: err}
	}
	if err := closeFn(tmp); err != nil {
		_ = removeFn(tmpPath)
		return n, &Error{Kind: ErrIO, Message: "close temp file", Details: path, Err: err}
	}
	if err := renameFn(tmpPath, path); err != nil {
		_ = removeFn(tmpPath)
		return n, &Error{Kind: ErrIO, Message: "rename temp file", Details: path, Err: err}
	}
	if err := syncDirectory(dir, path); err != nil {
		return n, err
	}
	return n, nil
}

func syncDirectory(dir, path string) error {
	// Windows does not permit opening directories as file handles for Sync.
	// File content is synced before publication; directory durability remains
	// best-effort on that platform.
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return &Error{Kind: ErrIO, Message: "open parent directory for sync", Details: path, Err: err}
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return &Error{Kind: ErrIO, Message: "sync parent directory", Details: path, Err: err}
	}
	return nil
}

// WriteCredentialFile atomically writes a private credential artifact with
// mode 0600. Application credentials declared through the credential
// authority should continue to use that authority instead.
func WriteCredentialFile(path string, data []byte) error {
	return WriteFileAtomic(path, data, SecretFilePerm)
}

// EnsureDirectory creates a directory through the reviewed storage seam.
func EnsureDirectory(path string, perm os.FileMode) error {
	if perm == 0 {
		perm = DefaultDirPerm
	}
	if err := mkdirAllFn(path, perm); err != nil {
		return &Error{Kind: ErrIO, Message: "create directory", Details: path, Err: err}
	}
	return nil
}

// OpenFile opens a managed filesystem object with an explicit creation mode.
// Callers choose the access flags and own the returned handle.
func OpenFile(path string, flags int, perm os.FileMode) (*os.File, error) {
	if perm == 0 {
		return nil, &Error{Kind: ErrInvalidInput, Message: "open file requires an explicit mode", Details: path}
	}
	file, err := os.OpenFile(path, flags, perm)
	if err != nil {
		return nil, &Error{Kind: ErrIO, Message: "open file", Details: path, Err: err}
	}
	return file, nil
}

// CreateTempFile reserves a private scratch file. As with os.CreateTemp,
// an empty parent uses the system temporary directory. The caller must close
// the handle and remove the file when the operation ends.
func CreateTempFile(parent, pattern string) (*os.File, error) {
	file, err := createTempFn(parent, pattern)
	if err != nil {
		return nil, &Error{Kind: ErrIO, Message: "create temporary file", Details: parent, Err: err}
	}
	return file, nil
}

// CreateTempDir creates a uniquely named managed scratch directory.
func CreateTempDir(parent, pattern string) (string, error) {
	path, err := os.MkdirTemp(parent, pattern)
	if err != nil {
		return "", &Error{Kind: ErrIO, Message: "create temporary directory", Details: parent, Err: err}
	}
	return path, nil
}

// CreateSymlink creates a managed symbolic link while preserving its exact link text.
func CreateSymlink(target, path string) error {
	if err := os.Symlink(target, path); err != nil {
		return &Error{Kind: ErrIO, Message: "create symbolic link", Details: path, Err: err}
	}
	return nil
}

// RemoveTree removes a managed tree and all of its contents.
func RemoveTree(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return &Error{Kind: ErrIO, Message: "remove tree", Details: path, Err: err}
	}
	return nil
}

// OpenAppendFile opens a managed append-only file after creating its parent.
// Callers remain responsible for closing the returned handle.
func OpenAppendFile(path string, perm os.FileMode) (*os.File, error) {
	if err := EnsureDirectory(filepath.Dir(path), DefaultDirPerm); err != nil {
		return nil, err
	}
	if perm == 0 {
		perm = DefaultFilePerm
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, perm)
	if err != nil {
		return nil, &Error{Kind: ErrIO, Message: "open append file", Details: path, Err: err}
	}
	return file, nil
}

// RenameFile and RemoveFile keep managed filesystem mutations behind the
// storage package's reviewed seam.
func RenameFile(source, destination string) error {
	if err := renameFn(source, destination); err != nil {
		return &Error{Kind: ErrIO, Message: "rename file", Details: source + " -> " + destination, Err: err}
	}
	return nil
}

func RemoveFile(path string) error {
	if err := removeFn(path); err != nil {
		return &Error{Kind: ErrIO, Message: "remove file", Details: path, Err: err}
	}
	return nil
}

// RenameFileDurable renames a managed file and syncs both containing
// directories so a cross-directory publication survives a host crash.
func RenameFileDurable(source, destination string) error {
	if err := renameFn(source, destination); err != nil {
		return &Error{Kind: ErrIO, Message: "rename file", Details: source + " -> " + destination, Err: err}
	}
	sourceErr := syncDirectory(filepath.Dir(source), source)
	destinationDir := filepath.Dir(destination)
	if filepath.Clean(destinationDir) == filepath.Clean(filepath.Dir(source)) {
		return sourceErr
	}
	return errors.Join(sourceErr, syncDirectory(destinationDir, destination))
}

// WriteFileAtomicInRoot has WriteFileAtomic's publication semantics while all
// path resolution remains anchored to the caller's open directory. The caller
// owns routing the root to the live or leased test workspace. No absolute-path
// reconstruction is used, so a symlink cannot redirect IO outside that root.
func WriteFileAtomicInRoot(root *os.Root, path string, data []byte, perm os.FileMode) error {
	if root == nil {
		return fmt.Errorf("atomic storage write requires an open root")
	}
	dir := filepath.Dir(path)
	if err := root.MkdirAll(dir, DefaultDirPerm); err != nil {
		return err
	}
	if perm == 0 {
		perm = DefaultFilePerm
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	temporary := filepath.Join(dir, ".tmp-"+hex.EncodeToString(token[:]))
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Chmod(perm); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return root.Rename(temporary, path)
}
