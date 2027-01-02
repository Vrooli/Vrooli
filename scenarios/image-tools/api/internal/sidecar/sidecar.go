// Package sidecar ships the in-repo Python backend (image_tools_sidecar) that
// the AI engine shells out to for CPU-tractable ONNX ops. The Python sources are
// embedded in the Go binary and materialized to a cache directory at boot; that
// directory is placed on PYTHONPATH so `python3 -m image_tools_sidecar.<op>`
// resolves regardless of the process working directory.
//
// Only the Python *code* is shipped this way. The runtime packages it imports
// (onnxruntime, Pillow, numpy) are host provisioning — see Provisioning and
// docs/reference/backends.md. This is deliberate: weights + heavy native wheels
// are not vendored into the Go binary.
package sidecar

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	corestorage "github.com/vrooli/api-core/storage"
)

// PackageName is the importable module name (and the embedded directory name).
const PackageName = "image_tools_sidecar"

//go:embed py/image_tools_sidecar/*.py py/sitecustomize.py
var pyFS embed.FS

// embedRoot is the path prefix inside pyFS the package lives under.
const embedRoot = "py"

// Materialize writes the embedded sidecar package under root/image_tools_sidecar
// and returns the directory that must be on PYTHONPATH (i.e. root). It is
// idempotent. Refresh changed code, including the interpreter guard, before
// starting workers. A warm start never waits for a sync on unchanged modules.
func Materialize(root string) (pythonPath string, err error) {
	if root == "" {
		return "", fmt.Errorf("sidecar: materialize root is empty")
	}
	var writes sync.WaitGroup
	var first sync.Once
	var writeErr error
	// Bound simultaneous file descriptors while allowing the filesystem to
	// group the cold start's atomic writes into fewer journal commits.
	slots := make(chan struct{}, 8)
	err = fs.WalkDir(pyFS, embedRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		// Strip the embed prefix so files land at <root>/image_tools_sidecar/...
		rel, relErr := filepath.Rel(embedRoot, p)
		if relErr != nil {
			return relErr
		}
		dest := filepath.Join(root, rel)
		if d.IsDir() {
			return corestorage.EnsureDirectory(dest, 0o755)
		}
		if strings.HasPrefix(d.Name(), "test_") {
			return nil
		}
		data, readErr := pyFS.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		if info, statErr := os.Lstat(dest); statErr == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
			if old, e := os.ReadFile(dest); e == nil && bytes.Equal(old, data) {
				return nil
			}
		}
		slots <- struct{}{}
		writes.Go(func() {
			defer func() { <-slots }()
			if e := corestorage.WriteFileAtomic(dest, data, 0o644); e != nil {
				first.Do(func() { writeErr = e })
			}
		})
		return nil
	})
	writes.Wait()
	err = errors.Join(err, writeErr)
	if err != nil {
		return "", fmt.Errorf("sidecar: materialize: %w", err)
	}
	return root, nil
}

// EnsureOnPath materializes the sidecar under root and prepends it to the
// process PYTHONPATH so child python3 invocations can import the package. Safe
// to call once at boot.
func EnsureOnPath(root string) (string, error) {
	path, err := Materialize(root)
	if err != nil {
		return "", err
	}
	existing := os.Getenv("PYTHONPATH")
	if existing == "" {
		if setErr := os.Setenv("PYTHONPATH", path); setErr != nil {
			return "", fmt.Errorf("sidecar: set PYTHONPATH: %w", setErr)
		}
	} else if !pathContains(existing, path) {
		if setErr := os.Setenv("PYTHONPATH", path+string(os.PathListSeparator)+existing); setErr != nil {
			return "", fmt.Errorf("sidecar: set PYTHONPATH: %w", setErr)
		}
	}
	return path, nil
}

func pathContains(list, want string) bool {
	for _, p := range strings.Split(list, string(os.PathListSeparator)) {
		if p == want {
			return true
		}
	}
	return false
}

// RuntimeLibraries returns the NVIDIA library directories (cudart, cudnn, ...)
// that live inside a private venv. CUDA-enabled wheels load them at import time
// even for CPU work, and they are not on the service's ambient loader path, so
// every process that imports torch from that venv puts them on LD_LIBRARY_PATH.
// python is the venv's interpreter path.
func RuntimeLibraries(python string) []string {
	if strings.TrimSpace(python) == "" {
		return nil
	}
	venv := filepath.Dir(filepath.Dir(python))
	matches, _ := filepath.Glob(filepath.Join(venv, "lib", "python*", "site-packages", "nvidia", "*", "lib"))
	var dirs []string
	for _, path := range matches {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			dirs = append(dirs, path)
		}
	}
	return dirs
}

// RuntimePythonPath lets a locked venv resolve its own packages before extra
// site-package directories carried in PYTHONPATH. Source entries retain their
// precedence, including the materialized sidecar and its startup guard.
// An empty result means the inherited path can be used as-is.
func RuntimePythonPath(python, inherited string) string {
	if python == "" || inherited == "" {
		return ""
	}
	var source, site []string
	for _, path := range filepath.SplitList(inherited) {
		switch strings.ToLower(filepath.Base(filepath.Clean(path))) {
		case "site-packages", "dist-packages":
			site = append(site, path)
		default:
			source = append(source, path)
		}
	}
	if len(site) == 0 {
		return ""
	}
	venv := filepath.Dir(filepath.Dir(python))
	if _, err := os.Stat(filepath.Join(venv, "pyvenv.cfg")); err != nil {
		return ""
	}
	paths, _ := filepath.Glob(filepath.Join(venv, "lib", "python*", "site-packages"))
	if path := filepath.Join(venv, "Lib", "site-packages"); isDirectory(path) {
		paths = append(paths, path)
	}
	if len(paths) != 1 || !isDirectory(paths[0]) {
		return ""
	}
	managed := filepath.Clean(paths[0])
	source = append(source, managed)
	for _, path := range site {
		if filepath.Clean(path) != managed {
			source = append(source, path)
		}
	}
	return strings.Join(source, string(os.PathListSeparator))
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
