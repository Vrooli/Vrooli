package lifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/tuning"
)

// Version 7 separates compiler environment watches from source files.
const closureCacheVersion = 7

type goExternalCompilerInput struct {
	LogicalName string `json:"logical_name"`
	Path        string `json:"path"`
	Digest      string `json:"digest"`
	Kind        string `json:"kind,omitempty"`
}

// closureCache is the durable dependency-closure record for one Go component.
// It lives beside the component's build output, not in a shared global cache,
// so two scenarios cannot invalidate or consume one another's inputs.
type closureCache struct {
	Version         int                       `json:"version"`
	Key             string                    `json:"key"`
	Inputs          []string                  `json:"inputs"`
	Files           []string                  `json:"files"`
	RepositoryFiles []string                  `json:"repository_files"`
	ExternalInputs  []goExternalCompilerInput `json:"external_inputs,omitempty"`
	EmbedWatches    []string                  `json:"embed_watches,omitempty"`
	Toolchain       string                    `json:"toolchain"`
	Invocation      string                    `json:"invocation"`
	Closure         string                    `json:"closure_fingerprint"`
	Authority       string                    `json:"authority_fingerprint"`
}

type sourceFingerprint struct {
	digest string
	err    error
}

type closureFingerprinter struct {
	readFile func(string) ([]byte, error)
	files    map[string]sourceFingerprint
	hash     hash.Hash
	buffer   []byte
}

func newClosureFingerprinter(deps hostProbeDeps) *closureFingerprinter {
	return &closureFingerprinter{readFile: deps.readFile, files: make(map[string]sourceFingerprint), hash: sha256.New(), buffer: make([]byte, 64<<10)}
}

// Reuse one buffer for this query, including large compiler executables. Read
// every byte on each independent check. No metadata substitutes for content.
func (f *closureFingerprinter) checksum(path string) (string, error) {
	if f.readFile != nil {
		data, err := f.readFile(path)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:]), nil
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	f.hash.Reset()
	// Hide File.WriteTo so io.CopyBuffer uses our buffer on every platform.
	if _, err := io.CopyBuffer(f.hash, struct{ io.Reader }{file}, f.buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(f.hash.Sum(nil)), nil
}

func (f *closureFingerprinter) digest(path string) (string, error) {
	path = filepath.Clean(path)
	if cached, ok := f.files[path]; ok {
		return cached.digest, cached.err
	}
	sum, err := f.checksum(path)
	result := sourceFingerprint{digest: sum, err: err}
	f.files[path] = result
	return result.digest, result.err
}

func closureCachePath(dir string) string {
	return filepath.Join(dir, ".vrooli-closure-go_module.json")
}

// A module with several entry points would evict every target on each
// pass. Give each output a stable slot. The invocation and all watched
// content are still verified on every hit. Single-output modules keep their original cache location.
func (i goBuildInvocation) closureCachePath() string {
	if !i.MultiOutput {
		return closureCachePath(i.Dir)
	}
	return filepath.Join(i.Dir, fmt.Sprintf(".vrooli-closure-go_module-%x.json", sha256.Sum256([]byte(i.Target))))
}

// closureCacheInputsRepresentable reports whether every watched input can be
// expressed relative to the repository root. On platforms where filepath.Rel
// cannot cross volume roots, an absolute watch path cannot be reconstructed
// from a future cache hit, so that closure must be resolved again.
func closureCacheInputsRepresentable(inputs []string) bool {
	for _, input := range inputs {
		if filepath.IsAbs(filepath.FromSlash(input)) {
			return false
		}
	}
	return true
}

func (fingerprints *closureFingerprinter) cacheKey(dir, repoRoot, toolchain string, inputs []string, deps hostProbeDeps) string {
	h := sha256.New()
	sourceDigest, sourceTreeComplete := closureSourceDigest(dir, fingerprints, deps)
	fmt.Fprintf(h, "component:%s\nrepository:%s\nsource:%s\n", filepath.Clean(dir), filepath.Clean(repoRoot), sourceDigest)
	addFile := func(label, path string) {
		digest, err := fingerprints.digest(path)
		if err != nil {
			fmt.Fprintf(h, "%s:error:%v\n", label, err)
			return
		}
		fmt.Fprintf(h, "%s:%s\n", label, digest)
	}
	addFile("go.mod", filepath.Join(dir, "go.mod"))
	addFile("go.sum", filepath.Join(dir, "go.sum"))
	root := filepath.Clean(repoRoot)
	paths := append([]string(nil), inputs...)
	sort.Strings(paths)
	for _, input := range paths {
		clean := filepath.Clean(filepath.FromSlash(input))
		if filepath.IsAbs(clean) {
			continue
		}
		path := filepath.Join(root, clean)
		info, err := os.Stat(path)
		if err != nil {
			fmt.Fprintf(h, "input:%s:error:%v\n", clean, err)
			continue
		}
		if info.IsDir() {
			if sourceTreeComplete && pathUnderRoot(filepath.Clean(dir), path) {
				// The component digest covers compiler sources under its module root,
				// including this package directory. A second walk adds no freshness.
				fmt.Fprintf(h, "module-package:%s\n", clean)
				continue
			}
			fmt.Fprintf(h, "package:%s:%s\n", clean, goPackageSourceDigest(path, fingerprints, deps))
			continue
		}
		addFile("input:"+clean, path)
	}
	fmt.Fprintf(h, "toolchain:%s\n", strings.TrimSpace(toolchain))
	return fmt.Sprintf("%x", h.Sum(nil))
}

// goPackageSourceDigest fingerprints build-source files in the resolved package
// directory. Walking descendants of a local replace (especially the repo
// root) makes an unrelated scenario edit invalidate every consumer's closure.
func goPackageSourceDigest(root string, fingerprints *closureFingerprinter, deps hostProbeDeps) string {
	walkDir := deps.walkDir
	if walkDir == nil {
		walkDir = filepath.WalkDir
	}
	records := []string{}
	err := walkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			records = append(records, fmt.Sprintf("walk-error:%s:%v", filepath.ToSlash(path), walkErr))
			return nil
		}
		if entry.IsDir() {
			if path != root {
				return fs.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if !isGoBuildSource(name) || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		digest, err := fingerprints.digest(path)
		if err != nil {
			records = append(records, fmt.Sprintf("read-error:%s:%v", filepath.ToSlash(path), err))
			return nil
		}
		records = append(records, fmt.Sprintf("%s:%s", name, digest))
		return nil
	})
	if err != nil {
		records = append(records, fmt.Sprintf("walk-error:%s:%v", filepath.ToSlash(root), err))
	}
	sort.Strings(records)
	h := sha256.New()
	for _, record := range records {
		fmt.Fprintln(h, record)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// closureSourceDigest fingerprints compiler source under one component module.
// Besides Go files that can change the import closure, non-test compiler inputs
// must invalidate freshness when added, removed, or changed. Module files alone
// are insufficient: moving an import between internal packages leaves
// go.mod/go.sum unchanged. The digest is content-based, independent of mtimes.
func closureSourceDigest(root string, fingerprints *closureFingerprinter, deps hostProbeDeps) (string, bool) {
	walkDir := deps.walkDir
	if walkDir == nil {
		walkDir = filepath.WalkDir
	}

	records := []string{}
	complete := true
	err := walkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			complete = false
			records = append(records, fmt.Sprintf("walk-error:%s:%v", filepath.ToSlash(path), walkErr))
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if !isGoBuildSource(name) {
			return nil
		}
		digest, err := fingerprints.digest(path)
		if err != nil {
			records = append(records, fmt.Sprintf("read-error:%s:%v", filepath.ToSlash(path), err))
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			records = append(records, fmt.Sprintf("rel-error:%s:%v", filepath.ToSlash(path), err))
			return nil
		}
		records = append(records, fmt.Sprintf("%s:%s", filepath.ToSlash(relative), digest))
		return nil
	})
	if err != nil {
		complete = false
		records = append(records, fmt.Sprintf("walk-error:%s:%v", filepath.ToSlash(root), err))
	}
	sort.Strings(records)
	h := sha256.New()
	for _, record := range records {
		fmt.Fprintln(h, record)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), complete
}

func readClosureCache(path, toolchain string, read func(string) ([]byte, error)) (closureCache, bool) {
	if read == nil {
		read = os.ReadFile
	}
	data, err := read(path)
	if err != nil {
		return closureCache{}, false
	}
	var cached closureCache
	if json.Unmarshal(data, &cached) != nil || cached.Version != closureCacheVersion || cached.Toolchain != toolchain || len(cached.Inputs) == 0 || len(cached.Files) == 0 || len(cached.Closure) != 64 || len(cached.Authority) != 64 {
		return closureCache{}, false
	}
	return cached, true
}

func writeClosureCache(path string, cached closureCache) error {
	data, err := json.MarshalIndent(cached, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".vrooli-closure-go_module-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(tuning.PermFile); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// Embed patterns can acquire new files without changing a Go source. Watch the
// matched trees for cache refresh; only go-list's actual EmbedFiles enter the
// build manifest (so hidden or otherwise excluded assets are not build inputs).
func resolvedClosureCacheKey(dir, root, toolchain string, cached closureCache, deps hostProbeDeps, watches *closureFingerprinter) string {
	if watches == nil {
		watches = newClosureFingerprinter(deps)
	}
	h := sha256.New()
	fmt.Fprintln(h, watches.cacheKey(dir, root, toolchain, cached.Inputs, deps))
	fmt.Fprintf(h, "closure:%s\n", cached.Closure)
	for _, pattern := range cached.EmbedWatches {
		matches, err := filepath.Glob(pattern)
		fmt.Fprintf(h, "pattern:%s:error:%v\n", pattern, err)
		for _, match := range matches {
			err := filepath.WalkDir(match, func(path string, entry fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if entry.IsDir() {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				fmt.Fprintf(h, "%s:%x\n", path, sha256.Sum256(data))
				return nil
			})
			fmt.Fprintf(h, "walk:%v\n", err)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// New C/assembly/swig files can change go-list's compiled file set too.
func isGoBuildSource(name string) bool {
	return buildinfo.IsGoBuildSource(name)
}
