// Package retainedruntime retains explicitly declared runtime bytes. A release is
// not a health receipt, authority grant, or proof of historically loaded modules.
package retainedruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/fsx"
)

const limitation = "Captured current declared runtime files, not proof of modules previously loaded by a running process. Selection is not proof of health or authority."
const stagedLimitation = "Captured externally staged runtime files. The observed process identity does not attest these bytes or modules previously loaded by that process. Selection is not proof of health or authority."

var (
	ErrSelectionConflict = errors.New("retained runtime selection conflict")
	names                = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	ids                  = regexp.MustCompile(`^[a-f0-9]{64}$`)
	selectionMu          sync.Mutex
)

type Store struct {
	base      string
	afterCopy func()
} // afterCopy is a deterministic mutation seam for package tests.
// CaptureSpec contains launch-contract metadata, never resolved environment values.
// ServiceManifest is normalized and hashed only; its contents are never persisted.
type CaptureSpec struct {
	Scenario, Variant, SourceDir, BuildIdentity, SourceRuntimeIdentity string
	ServiceManifest                                                    []byte
	ForbiddenPaths                                                     []string
	ArtifactDir                                                        string
	// MatchArtifactClosure optionally constrains capture to the artifact closure of a verified release.
	MatchArtifactClosure Release
}
type Interpreter struct {
	Command string `json:"command"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Mode    uint32 `json:"mode"`
}
type Release struct {
	SourceDir                                                               string
	ID, Scenario, Variant, RuntimeDir, BuildIdentity, SourceRuntimeIdentity string
	StateContract                                                           string
	ServiceManifestSHA256                                                   string
	Interpreters                                                            []Interpreter
	Paths                                                                   []string
	ProvenanceLimitation                                                    string `json:",omitempty"`
	artifactClosureDigest                                                   string
}
type Selection struct {
	SchemaVersion     int    `json:"schema_version"`
	Scenario          string `json:"scenario"`
	Variant           string `json:"variant"`
	ReleaseID         string `json:"release_id"`
	PreviousReleaseID string `json:"previous_release_id,omitempty"`
	OperationID       string `json:"operation_id"`
}
type closure struct {
	StateContract string   `json:"state_contract"`
	Version       int      `json:"version"`
	Paths         []string `json:"paths"`
	Interpreters  []string `json:"interpreters"`
}

type entry struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Mode   uint32 `json:"mode"`
	SHA256 string `json:"sha256,omitempty"`
	Target string `json:"target,omitempty"`
}
type manifest struct {
	SourceDir             string        `json:"source_dir"`
	SchemaVersion         int           `json:"schema_version"`
	Scenario              string        `json:"scenario"`
	Variant               string        `json:"variant"`
	BuildIdentity         string        `json:"build_identity"`
	SourceRuntimeIdentity string        `json:"source_runtime_identity"`
	ServiceManifestSHA256 string        `json:"service_manifest_sha256"`
	Closure               closure       `json:"closure"`
	Files                 []entry       `json:"files"`
	Interpreters          []Interpreter `json:"interpreters"`
	ProvenanceLimitation  string        `json:"provenance_limitation"`
}

func (m manifest) artifactClosureDigest() (string, error) {
	raw, err := json.Marshal(struct {
		Closure      closure
		Files        []entry
		Interpreters []Interpreter
	}{m.Closure, m.Files, m.Interpreters})
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}

func NewStore(base string) *Store { return &Store{base: base} }
func (s *Store) scope(scenario, variant string) (string, error) {
	if !names.MatchString(scenario) || !names.MatchString(variant) || scenario == "." || variant == "." || scenario == ".." || variant == ".." {
		return "", fmt.Errorf("invalid scenario or variant")
	}
	if !filepath.IsAbs(s.base) {
		return "", fmt.Errorf("store base must be absolute")
	}
	return filepath.Join(s.base, scenario, variant), nil
}

func validPath(p string) bool {
	return p != "" && p != "." && !filepath.IsAbs(p) && filepath.ToSlash(filepath.Clean(p)) == p && p != ".." && !strings.HasPrefix(p, "../") && !strings.Contains(p, "\\")
}

func forbidden(p string, extras []string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".git" || part == ".env" || strings.HasPrefix(part, ".env.") || part == "credentials" || part == "secrets" {
			return true
		}
	}
	if p == ".vrooli" || strings.HasPrefix(p, ".vrooli/") {
		return true
	}
	for _, x := range extras {
		if p == x || strings.HasPrefix(p, x+"/") {
			return true
		}
	}
	return false
}

func decode(b []byte, v any) error {
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing JSON content")
	}
	return nil
}
func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func runtimePathsForVariant(paths []string, variant string) ([]string, error) {
	variant = strings.TrimSpace(variant)
	if !names.MatchString(variant) || variant == "." || variant == ".." {
		return nil, fmt.Errorf("invalid runtime variant %q", variant)
	}
	resolved := make([]string, len(paths))
	for i, path := range paths {
		resolved[i] = strings.ReplaceAll(path, "{variant}", variant)
		if !validPath(resolved[i]) {
			return nil, fmt.Errorf("invalid runtime path %q for variant %q", path, variant)
		}
	}
	return resolved, nil
}

// Each scan and copy hashes the bytes independently. Hide File.WriteTo so
// small assets reuse a caller-owned buffer rather than allocating one each.
func hashFile(path string, dst io.Writer, buffer []byte) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if dst == nil {
		dst = h
	} else {
		dst = io.MultiWriter(dst, h)
	}
	if _, err := io.CopyBuffer(dst, struct{ io.Reader }{f}, buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// realPath refuses directory aliases in the store; source symlinks are checked
// separately against the completed captured tree.
func realPath(path string) error {
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if e == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink store path: %s", p)
		}
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

func privateDir(p string) error {
	if e := realPath(p); e != nil {
		return e
	}
	if e := os.MkdirAll(p, 0o700); e != nil {
		return e
	}
	st, e := os.Stat(p)
	if e != nil {
		return e
	}
	if st.Mode().Perm() != 0o700 {
		return fmt.Errorf("store directory must be private: %s", p)
	}
	return nil
}

func scan(ctx context.Context, root string, paths []string, extras []string) ([]entry, error) {
	seen := map[string]entry{}
	buffer := make([]byte, 32<<10)
	add := func(p string) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if !validPath(p) || forbidden(p, extras) {
			return fmt.Errorf("forbidden runtime path %q", p)
		}
		st, e := os.Lstat(filepath.Join(root, p))
		if e != nil {
			return e
		}
		if st.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return fmt.Errorf("special runtime mode: %s", p)
		}
		x := entry{Path: p, Mode: uint32(st.Mode().Perm())}
		switch {
		case st.Mode().IsRegular():
			x.Kind = "file"
			x.SHA256, e = hashFile(filepath.Join(root, p), nil, buffer)
		case st.IsDir():
			x.Kind = "dir"
		case st.Mode()&os.ModeSymlink != 0:
			x.Kind = "symlink"
			x.Target, e = os.Readlink(filepath.Join(root, p))
			if filepath.IsAbs(x.Target) || !validPath(filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(p), x.Target)))) {
				return fmt.Errorf("escaping symlink %s", p)
			}
		default:
			return fmt.Errorf("special runtime file %s", p)
		}
		if e != nil {
			return e
		}
		seen[p] = x
		return nil
	}
	for _, p := range paths {
		if !validPath(p) {
			return nil, fmt.Errorf("invalid runtime path %q", p)
		}
		for parent := filepath.Dir(p); parent != "."; parent = filepath.Dir(parent) {
			if e := add(parent); e != nil {
				return nil, e
			}
			if seen[parent].Kind != "dir" {
				return nil, fmt.Errorf("symlink ancestor %s", parent)
			}
		}
		e := filepath.WalkDir(filepath.Join(root, p), func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			rel, e := filepath.Rel(root, path)
			if e != nil {
				return e
			}
			return add(filepath.ToSlash(rel))
		})
		if e != nil {
			return nil, e
		}
	}
	result := make([]entry, 0, len(seen))
	for _, x := range seen {
		result = append(result, x)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result, nil
}

func checkLinks(root string, files []entry) error {
	for _, x := range files {
		if x.Kind != "symlink" {
			continue
		}
		p, e := filepath.EvalSymlinks(filepath.Join(root, x.Path))
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(root, p)
		if e != nil || !validPath(filepath.ToSlash(rel)) {
			return fmt.Errorf("symlink outside runtime: %s", x.Path)
		}
	}
	return nil
}

func resolveInterpreters(commands []string) ([]Interpreter, error) {
	out := []Interpreter{}
	seen := map[string]bool{}
	for _, name := range commands {
		if !names.MatchString(name) || seen[name] {
			return nil, fmt.Errorf("invalid interpreter %q", name)
		}
		seen[name] = true
		p, e := exec.LookPath(name)
		if e != nil {
			return nil, e
		}
		p, e = filepath.Abs(p)
		if e != nil {
			return nil, e
		}
		p, e = filepath.EvalSymlinks(p)
		if e != nil {
			return nil, e
		}
		st, e := os.Stat(p)
		if e != nil {
			return nil, e
		}
		if !st.Mode().IsRegular() || st.Mode().Perm()&0o111 == 0 {
			return nil, fmt.Errorf("interpreter not executable")
		}
		hash, e := hashFile(p, nil, nil)
		if e != nil {
			return nil, e
		}
		out = append(out, Interpreter{name, p, hash, uint32(st.Mode().Perm())})
	}
	return out, nil
}

func (s *Store) Capture(ctx context.Context, spec CaptureSpec) (Release, error) {
	return s.capture(ctx, spec, syncDir, config.SyncOwnedDirectoryChain)
}

func (s *Store) capture(ctx context.Context, spec CaptureSpec, syncDirectory, syncChain func(string) error) (out Release, retErr error) {
	fail := func(e error) (Release, error) { return Release{}, e }
	scope, e := s.scope(spec.Scenario, spec.Variant)
	if e != nil {
		return fail(e)
	}
	if spec.BuildIdentity == "" || !json.Valid(spec.ServiceManifest) {
		return fail(fmt.Errorf("build identity and JSON service manifest required"))
	}
	for _, p := range spec.ForbiddenPaths {
		if !validPath(p) {
			return fail(fmt.Errorf("invalid forbidden path"))
		}
	}
	source, e := filepath.EvalSymlinks(spec.SourceDir)
	if e != nil {
		return fail(e)
	}
	source, e = filepath.Abs(source)
	if e != nil {
		return fail(e)
	}
	artifactRoot, e := s.captureArtifactRoot(source, spec.ArtifactDir)
	if e != nil {
		return fail(e)
	}
	closurePath := filepath.Join(source, ".vrooli/runtime-release.json")
	if e = realPath(closurePath); e != nil {
		return fail(e)
	}
	b, e := os.ReadFile(closurePath)
	if e != nil {
		return fail(e)
	}
	var c closure
	if e = decode(b, &c); e != nil {
		return fail(e)
	}
	if c.Version != 1 || len(c.Paths) == 0 || strings.TrimSpace(c.StateContract) == "" {
		return fail(fmt.Errorf("complete version 1 runtime closure required"))
	}
	paths, e := runtimePathsForVariant(c.Paths, spec.Variant)
	if e != nil {
		return fail(e)
	}
	files, e := scan(ctx, artifactRoot, paths, spec.ForbiddenPaths)
	if e != nil {
		return fail(e)
	}
	interpreters, e := resolveInterpreters(c.Interpreters)
	if e != nil {
		return fail(e)
	}
	var serviceValue any
	if e = json.Unmarshal(spec.ServiceManifest, &serviceValue); e != nil {
		return fail(e)
	}
	normalized, e := json.Marshal(serviceValue)
	if e != nil {
		return fail(e)
	}
	m := manifest{SourceDir: source, SchemaVersion: 1, Scenario: spec.Scenario, Variant: spec.Variant, BuildIdentity: spec.BuildIdentity, SourceRuntimeIdentity: spec.SourceRuntimeIdentity, ServiceManifestSHA256: digest(normalized), Closure: c, Files: files, Interpreters: interpreters, ProvenanceLimitation: limitation}
	if spec.MatchArtifactClosure.ID != "" {
		closureDigest, err := m.artifactClosureDigest()
		if err != nil {
			return fail(err)
		}
		if closureDigest != spec.MatchArtifactClosure.artifactClosureDigest {
			return fail(fmt.Errorf("staged artifact closure differs from the verified serving release"))
		}
	}
	if e = privateDir(s.base); e != nil {
		return fail(e)
	}
	if e = privateDir(filepath.Dir(scope)); e != nil {
		return fail(e)
	}
	if e = privateDir(scope); e != nil {
		return fail(e)
	}
	if e = recoverStages(scope); e != nil {
		return fail(fmt.Errorf("recover interrupted capture: %w", e))
	}
	unlock, e := captureLock(scope, false)
	if e != nil {
		return fail(e)
	}
	defer unlock()
	stage, e := os.MkdirTemp(scope, stagePrefix)
	if e != nil {
		return fail(e)
	}
	defer func() {
		if stage != "" {
			if err := discardStage(stage, files); err != nil {
				out = Release{}
				retErr = errors.Join(retErr, fmt.Errorf("discard unpublished release: %w", err))
			}
		}
	}()
	runtime := filepath.Join(stage, "runtime")
	if e = os.Mkdir(runtime, 0o700); e != nil {
		return fail(e)
	}
	if e = stageRuntime(ctx, artifactRoot, runtime, files, syncDirectory); e != nil {
		return fail(e)
	}
	if s.afterCopy != nil {
		s.afterCopy()
	}
	after, e := scan(ctx, artifactRoot, paths, spec.ForbiddenPaths)
	if e != nil {
		return fail(e)
	}
	if !reflect.DeepEqual(files, after) {
		return fail(fmt.Errorf("source changed during capture"))
	}
	again, e := os.ReadFile(closurePath)
	if e != nil || !reflect.DeepEqual(b, again) {
		return fail(fmt.Errorf("runtime closure changed during capture"))
	}
	if e = checkLinks(runtime, files); e != nil {
		return fail(e)
	}
	raw, e := json.Marshal(m)
	if e != nil {
		return fail(e)
	}
	id := digest(raw)
	if e = config.WriteOwnedFileAtomicLocked(filepath.Join(stage, "manifest.json"), raw, 0o600); e != nil {
		return fail(e)
	}
	// The runtime children and manifest inode are durable. Persist the runtime
	// root, the private stage containing both entries and every ancestor before
	// the single rename that makes this release addressable.
	if e = syncChain(runtime); e != nil {
		return fail(e)
	}
	if e = ctx.Err(); e != nil {
		return fail(e)
	}
	if e = os.Rename(stage, filepath.Join(scope, id)); e != nil {
		if _, v := s.Verify(ctx, spec.Scenario, spec.Variant, id); v != nil {
			return fail(e)
		}
		// Renew the grace period when a duplicate capture returns an old ID.
		now := time.Now()
		if e = os.Chtimes(filepath.Join(scope, id), now, now); e != nil {
			return fail(e)
		}
	} else {
		stage = "" // The renamed tree belongs to the retained release.
	}
	if e = syncDirectory(scope); e != nil {
		return fail(fmt.Errorf("release %s visible but directory durability unconfirmed: %w", id, e))
	}
	release, err := s.Verify(ctx, spec.Scenario, spec.Variant, id)
	if err == nil && spec.ArtifactDir != "" {
		release.ProvenanceLimitation = stagedLimitation
	}
	return release, err
}

func (s *Store) captureArtifactRoot(source, artifactDir string) (string, error) {
	if artifactDir == "" {
		return source, nil
	}
	root, err := filepath.Abs(artifactDir)
	if err != nil {
		return "", err
	}
	if err := realPath(root); err != nil {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return "", fmt.Errorf("staged artifact directory must be a private directory (0700)")
	}
	for _, owned := range []string{source, s.base} {
		for _, pair := range [][2]string{{owned, root}, {root, owned}} {
			contained, err := fsx.Within(pair[0], pair[1])
			if err != nil {
				return "", err
			}
			if contained {
				return "", fmt.Errorf("staged artifact directory must be separate from the canonical source and release store")
			}
		}
	}
	return root, nil
}

func syncDir(p string) error {
	f, e := os.Open(p)
	if e != nil {
		return e
	}
	return errors.Join(f.Sync(), f.Close())
}
