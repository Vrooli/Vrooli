package onboard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// gitWorkingTreeSource is the production WorkingTreeSource: it enumerates the
// control plane's local working tree with git and computes a deterministic
// content digest over it. It is the single place the onboard domain shells out to
// git for a working-tree ship; the transport (tar-over-ssh) lives in the
// SSHDriver.
//
// The tree it ships is every committed file in its present state, plus the new
// files that belong to the product (ship_policy.go). That is the operator's
// actual working state without build junk and without private work kept beside
// it — the whole point of the mode is that uncommitted work onboards without a
// commit. Required offline source inputs, such as the Proto
// vendor snapshots, are explicitly unignored and checked by the source-closure
// validator below. The .git directory is never shipped and never touched on the
// node: a node checkout may carry its own git base (for branch updates), and
// its provenance for a working-tree ship is the base HEAD + digest the op
// records. The ship itself is an in-place delta (tree_delta.go).
type gitWorkingTreeSource struct {
	repoDir      string
	copies       checkoutCopies
	run          func(ctx context.Context, dir, name string, args ...string) ([]byte, error)
	materializes sync.Mutex
}

// NewWorkingTreeSource constructs the production WorkingTreeSource over the
// control-plane checkout root. An empty repoDir lets git discover the repository
// from the process working directory (inside the monorepo in production); main.go
// passes the same dir the cprev resolver uses (BRIDGE_CP_REPO_DIR). copyDir is
// where the copy that is sent stays; it can be deleted while nothing is sent.
func NewWorkingTreeSource(repoDir, copyDir string) WorkingTreeSource {
	return &gitWorkingTreeSource{
		repoDir: strings.TrimSpace(repoDir),
		copies:  checkoutCopies{dir: copyDir},
		run:     execGit,
	}
}

var _ WorkingTreeSource = (*gitWorkingTreeSource)(nil)

// offlineProtoSourceRoots hold the Buf sources kept beside Go's vendor tree.
var offlineProtoSourceRoots = []string{
	"packages/proto/vendor/googleapis",
	"packages/proto/vendor/protovalidate",
}

// validateGenerators refuses a list without a program that setup runs over there
// to generate a package. An ignore rule for build output can hide one.
func validateGenerators(root string, files []string, listed map[string]struct{}) error {
	for _, manifest := range files {
		if matched, _ := path.Match("packages/*/.vrooli/package.json", manifest); !matched {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(manifest)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var pkg struct {
			Package struct {
				Lifecycle struct {
					Generate []struct {
						Run []string `json:"run"`
					} `json:"generate"`
				} `json:"lifecycle"`
			} `json:"package"`
		}
		if err := json.Unmarshal(data, &pkg); err != nil {
			return fmt.Errorf("read %s: %w", manifest, err)
		}
		for _, command := range pkg.Package.Lifecycle.Generate {
			for _, word := range command.Run {
				program := path.Join(path.Dir(path.Dir(manifest)), word)
				info, err := os.Stat(filepath.Join(root, filepath.FromSlash(program)))
				if err != nil || !info.Mode().IsRegular() {
					continue
				}
				if _, ok := listed[program]; !ok {
					return fmt.Errorf("%s is needed to set up a computer, but Git ignores it, so it would not be sent; make an exception for it in .gitignore", program)
				}
			}
		}
	}
	return nil
}

// bridgeSourceClosureFiles are small control-plane contracts that every plain
// working-tree shipment must carry. They are not generated build output and
// cannot be reconstructed safely on a node: repo-contract.json is the shared
// authority used by the node-side CLI to resolve its runtime-home paths during
// cleanup and maintenance.
var bridgeSourceClosureFiles = []string{
	".vrooli/repo-contract.json",
}

// execGit runs one command capturing stdout; stderr rides the error.
func execGit(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), msg)
		}
		return nil, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return out, nil
}

func (g *gitWorkingTreeSource) Snapshot(ctx context.Context, desktop *NodePlatform) (_ WorkingTreeSnapshot, release func(), err error) {
	// Resolve the repo root so the returned RepoDir is absolute and the file list
	// is relative to a stable base (the SSHDriver tars from RepoDir).
	rootOut, err := g.run(ctx, g.repoDir, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return WorkingTreeSnapshot{}, nil, fmt.Errorf("resolve control-plane repo root: %w", err)
	}
	root := strings.TrimSpace(string(rootOut))
	if root == "" {
		return WorkingTreeSnapshot{}, nil, fmt.Errorf("control-plane repo root is empty")
	}

	headOut, err := g.run(ctx, root, "git", "rev-parse", "HEAD")
	if err != nil {
		return WorkingTreeSnapshot{}, nil, fmt.Errorf("resolve control-plane HEAD: %w", err)
	}
	base := strings.TrimSpace(string(headOut))
	branch := ""
	if branchOut, branchErr := g.run(ctx, root, "git", "rev-parse", "--abbrev-ref", "HEAD"); branchErr == nil {
		if value := strings.TrimSpace(string(branchOut)); value != "HEAD" {
			branch = value
		}
	}

	gitDir := ""
	if out, gitErr := g.run(ctx, root, "git", "rev-parse", "--absolute-git-dir"); gitErr == nil {
		gitDir = strings.TrimSpace(string(out))
	}

	policy, err := loadShipPolicy(root)
	if err != nil {
		return WorkingTreeSnapshot{}, nil, err
	}
	files, committed, err := g.sources(ctx, root, policy)
	if err != nil {
		return WorkingTreeSnapshot{}, nil, fmt.Errorf("enumerate working tree: %w", err)
	}
	files, held := policy.withoutSecrets(root, files, committed)
	dir, release, err := g.copies.take()
	if err != nil {
		return WorkingTreeSnapshot{}, nil, err
	}
	defer func() {
		if err != nil {
			release()
			release = nil
		}
	}()
	if err := copyCheckout(ctx, root, dir, files); err != nil {
		return WorkingTreeSnapshot{}, release, err
	}
	if desktop != nil {
		if files, err = desktopSources(ctx, dir, *desktop); err != nil {
			return WorkingTreeSnapshot{}, release, fmt.Errorf("enumerate working tree: %w", err)
		}
		files, held = appendRequiredSourceFiles(dir, files, bridgeSourceClosureFiles), nil
	} else if err := validateWorkingTreeSourceClosure(dir, files); err != nil {
		return WorkingTreeSnapshot{}, release, err
	}
	// A file can have got a secret between the look and the copy. What is sent
	// is the copy, so the copy decides.
	files, late := policy.withoutSecrets(dir, files, committed)
	held = append(held, late...)
	digest, entries, err := digestFileEntries(dir, files)
	if err != nil {
		return WorkingTreeSnapshot{}, release, err
	}
	// Git still lists a file that was deleted here and not yet committed. It is
	// not part of this copy, so a computer that has it loses it.
	files = slices.DeleteFunc(files, func(file string) bool { return entries[file] == "" })
	return WorkingTreeSnapshot{
		BaseHEAD:   base,
		BaseBranch: branch,
		Digest:     digest,
		RepoDir:    dir,
		GitDir:     gitDir,
		Files:      files,
		Held:       held,
		Entries:    entries,
	}, release, nil
}

// sources lists what a copy of this checkout consists of, and which of it is
// committed.
func (g *gitWorkingTreeSource) sources(ctx context.Context, root string, policy shipPolicy) (files, committed []string, err error) {
	list := func(args ...string) ([]string, error) {
		out, err := g.run(ctx, root, "git", append([]string{"ls-files", "-z"}, args...)...)
		return splitNUL(out), err
	}
	if committed, err = list("-c"); err != nil {
		return nil, nil, err
	}
	others, err := list("-o", "--exclude-standard")
	if err != nil {
		return nil, nil, err
	}
	files = appendRequiredSourceFiles(root, dedupeSorted(policy.source(committed, others)), bridgeSourceClosureFiles)
	return files, committed, nil
}

// Materialize checks out an exact commit in a temporary Git worktree so pinned
// onboarding can cross-build the same node bundle working-tree mode ships,
// without mutating the control-plane checkout. If the commit is not yet in the
// local object database, it is fetched from origin once before failing; callers
// still treat a truly unavailable commit as unavailable prebuilt artifacts and
// may fall back to a node-side source build.
func (g *gitWorkingTreeSource) Materialize(ctx context.Context, revision string) (string, func(), error) {
	g.materializes.Lock()
	defer g.materializes.Unlock()
	revision = strings.TrimSpace(revision)
	if revision == "" {
		return "", nil, fmt.Errorf("pinned tree revision is required")
	}
	if strings.HasPrefix(revision, "-") {
		return "", nil, fmt.Errorf("pinned tree revision %q must not start with '-'", revision)
	}
	rootOut, err := g.run(ctx, g.repoDir, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil, fmt.Errorf("resolve control-plane repo root: %w", err)
	}
	root := strings.TrimSpace(string(rootOut))
	if root == "" {
		return "", nil, fmt.Errorf("control-plane repo root is empty")
	}
	if _, err := g.run(ctx, root, "git", "cat-file", "-e", revision+"^{commit}"); err != nil {
		// The revision resolver may have validated a commit against the remote
		// that the local clone has not fetched yet. Fetch it into the object
		// database (never touching the working tree) and retry before declaring
		// pinned prebuilds unavailable.
		fetchCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		_, fetchErr := g.run(fetchCtx, root, "git", "fetch", "--no-tags", "origin", revision)
		if fetchErr != nil {
			// Some remotes reject fetching an arbitrary SHA even when the commit
			// is reachable from a branch. Fall back to the configured remote
			// refspec once before declaring the commit unavailable.
			_, fullFetchErr := g.run(fetchCtx, root, "git", "fetch", "--no-tags", "origin")
			if fullFetchErr != nil {
				cancel()
				return "", nil, fmt.Errorf("target commit %s is not available in the control-plane checkout and could not be fetched from origin: %v (full refspec fetch: %v; local lookup: %v)", revision, fetchErr, fullFetchErr, err)
			}
		}
		cancel()
		if _, err = g.run(ctx, root, "git", "cat-file", "-e", revision+"^{commit}"); err != nil {
			return "", nil, fmt.Errorf("target commit %s is still not available in the control-plane checkout after fetching from origin: %w", revision, err)
		}
	}
	dir, err := os.MkdirTemp("", "vrooli-bridge-pinned-*")
	if err != nil {
		return "", nil, fmt.Errorf("create pinned worktree staging path: %w", err)
	}
	if err := os.Remove(dir); err != nil {
		return "", nil, fmt.Errorf("prepare pinned worktree staging path: %w", err)
	}
	if _, err := g.run(ctx, root, "git", "worktree", "add", "--detach", dir, revision); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, fmt.Errorf("materialize target commit %s: %w", revision, err)
	}
	cleanup := func() {
		g.materializes.Lock()
		defer g.materializes.Unlock()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, removeErr := g.run(cleanupCtx, root, "git", "worktree", "remove", "--force", dir); removeErr != nil {
			_, _ = g.run(cleanupCtx, root, "git", "worktree", "prune")
		}
		_ = os.RemoveAll(dir)
	}
	return dir, cleanup, nil
}

var _ PinnedTreeSource = (*gitWorkingTreeSource)(nil)

// validateWorkingTreeSourceClosure fails before any SSH transfer when the
// working-tree enumeration omits required offline Proto inputs. This catches a
// global-ignore regression or an incomplete local vendor snapshot at the
// control plane, where the remediation is clear, instead of producing a late
// remote buf/validate/validate.proto error.
func validateWorkingTreeSourceClosure(root string, files []string) error {
	listed := make(map[string]struct{}, len(files))
	for _, rel := range files {
		listed[filepath.ToSlash(rel)] = struct{}{}
	}
	for _, rel := range bridgeSourceClosureFiles {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if _, err := os.Stat(abs); err != nil {
			return fmt.Errorf("working-tree source is incomplete: required Bridge contract %s is unavailable: %w", rel, err)
		}
		if _, ok := listed[rel]; !ok {
			return fmt.Errorf("working-tree source is incomplete: required Bridge contract %s was not enumerated", rel)
		}
	}

	if err := validateGenerators(root, files, listed); err != nil {
		return err
	}

	protoRoot := filepath.Join(root, "packages", "proto")
	if _, err := os.Stat(filepath.Join(protoRoot, "buf.yaml")); os.IsNotExist(err) {
		// A non-Vrooli repository is allowed through this generic source seam;
		// the production Bridge control plane always has packages/proto/buf.yaml.
		return nil
	} else if err != nil {
		return fmt.Errorf("inspect Proto workspace: %w", err)
	}
	if err := validateProtoVendor(root, listed); err != nil {
		return err
	}

	var missing []string
	for _, relRoot := range offlineProtoSourceRoots {
		absRoot := filepath.Join(root, filepath.FromSlash(relRoot))
		info, err := os.Stat(absRoot)
		if os.IsNotExist(err) {
			missing = append(missing, relRoot+"/")
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect required Proto source %s: %w", relRoot, err)
		}
		if !info.IsDir() {
			missing = append(missing, relRoot+"/ (directory required)")
			continue
		}
		err = filepath.WalkDir(absRoot, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if _, ok := listed[filepath.ToSlash(rel)]; !ok {
				missing = append(missing, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("inspect required Proto source %s: %w", relRoot, err)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	const maxReported = 8
	detail := missing
	if len(detail) > maxReported {
		detail = append(append([]string(nil), detail[:maxReported]...), fmt.Sprintf("... and %d more", len(missing)-maxReported))
	}
	return fmt.Errorf("working-tree source is incomplete: required offline Proto inputs were not enumerated: %s; restore packages/proto/vendor/googleapis and packages/proto/vendor/protovalidate (run 'cd packages/proto && make refresh-vendor' only when a BSR refresh is intended)", strings.Join(detail, ", "))
}

// The receiving host runs the Proto generator with Go's default vendor mode.
// Check the packages named by Go itself. A blanket ignore rule for a CLI name
// once hid the entire directory containing both local replacement modules.
func validateProtoVendor(root string, listed map[string]struct{}) error {
	const base = "packages/proto/vendor/"
	index := base + "modules.txt"
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(index)))
	if errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(root, "packages", "proto", "go.mod")); errors.Is(err, os.ErrNotExist) {
			return nil // A schema-only workspace has no Go generator.
		}
	}
	if err != nil {
		return fmt.Errorf("inspect offline Proto generator dependencies: %w", err)
	}
	if _, ok := listed[index]; !ok {
		return fmt.Errorf("working-tree source is incomplete: %s is required for offline Proto generation", index)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		pkg := strings.TrimSpace(line)
		if pkg == "" || strings.HasPrefix(pkg, "#") {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(pkg)) || path.Clean(pkg) != pkg {
			return fmt.Errorf("invalid package path %q in %s", pkg, index)
		}
		dir := base + pkg
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			return fmt.Errorf("inspect offline Proto generator dependency %s: %w", dir, err)
		}
		found := false
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			found = true
			file := dir + "/" + entry.Name()
			if _, ok := listed[file]; !ok {
				return fmt.Errorf("working-tree source is incomplete: %s is needed for offline Proto generation but would not be sent. Check .gitignore", file)
			}
		}
		if !found {
			return fmt.Errorf("working-tree source is incomplete: %s has no Go sources for offline Proto generation", dir)
		}
	}
	return nil
}

func appendRequiredSourceFiles(root string, files, required []string) []string {
	seen := make(map[string]struct{}, len(files)+len(required))
	for _, rel := range files {
		seen[filepath.ToSlash(rel)] = struct{}{}
	}
	for _, rel := range required {
		rel = filepath.ToSlash(strings.TrimSpace(rel))
		if rel == "" {
			continue
		}
		if _, ok := seen[rel]; ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			files = append(files, rel)
			seen[rel] = struct{}{}
		}
	}
	return dedupeSorted(files)
}

// splitNUL splits git's NUL-terminated output into non-empty entries.
func splitNUL(b []byte) []string {
	parts := strings.Split(string(b), "\x00")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// dedupeSorted sorts and de-duplicates a path list so the content digest is
// order-independent.
func dedupeSorted(in []string) []string {
	sort.Strings(in)
	out := in[:0:0]
	var last string
	for i, p := range in {
		if i == 0 || p != last {
			out = append(out, p)
		}
		last = p
	}
	return out
}

// digestFiles computes a deterministic sha256 over the sorted file list: for each
// path, the running hash absorbs "<path>\0<kind><hex-content-hash>\n" where kind
// is 'f' for a regular (or vanished) file and 'l' for a symlink. Entries are
// hashed exactly as writeTarStream ships them — Lstat, never following symlinks:
// a regular file's hash covers its content, a symlink's covers its target string
// (git tracks the link itself, and the monorepo tracks symlinks to directories
// that os.Open would EISDIR on). The kind byte domain-separates the two so a file
// whose content spells a link target cannot collide with the link. A path that
// vanished between enumeration and hashing (a concurrent delete) is absorbed as
// an empty 'f' hash so the digest stays defined rather than erroring. It is
// content-addressed: the same working tree yields the same digest, and any
// content or link-target change changes it.
func digestFiles(root string, files []string) (string, error) {
	digest, _, err := digestFileEntries(root, files)
	return digest, err
}

// fingerprint is how one file is known: its kind, executable bit and content.
func fingerprint(info os.FileInfo, link string, content []byte) string {
	kind, exec := byte('f'), byte('-')
	if info.Mode()&os.ModeSymlink != 0 {
		kind, content = 'l', []byte(link)
	} else if info.Mode()&0o111 != 0 {
		exec = 'x'
	}
	sum := sha256.Sum256(content)
	return string([]byte{kind, exec}) + ":" + hex.EncodeToString(sum[:])
}

// digestFileEntries returns the snapshot digest and, for every file present on
// disk, a fingerprint of its kind, executable bit, and content hash.
func digestFileEntries(root string, files []string) (string, map[string]string, error) {
	h := sha256.New()
	entries := make(map[string]string, len(files))
	for _, rel := range files {
		fh := sha256.New()
		kind := byte('f')
		exec := byte('-')
		present := true
		abs := filepath.Join(root, rel)
		info, err := os.Lstat(abs)
		switch {
		case os.IsNotExist(err):
			present = false
			// absorbed as the empty 'f' hash below
		case err != nil:
			return "", nil, fmt.Errorf("stat %s: %w", rel, err)
		case info.Mode()&os.ModeSymlink != 0:
			target, lerr := os.Readlink(abs)
			if lerr != nil {
				return "", nil, fmt.Errorf("readlink %s: %w", rel, lerr)
			}
			kind = 'l'
			fh.Write([]byte(target))
		case info.Mode().IsRegular():
			if info.Mode()&0o111 != 0 {
				exec = 'x'
			}
			f, oerr := os.Open(abs)
			if oerr == nil {
				if _, cerr := io.Copy(fh, f); cerr != nil {
					_ = f.Close()
					return "", nil, fmt.Errorf("hash %s: %w", rel, cerr)
				}
				_ = f.Close()
			} else if !os.IsNotExist(oerr) {
				return "", nil, fmt.Errorf("open %s: %w", rel, oerr)
			}
		}
		sum := hex.EncodeToString(fh.Sum(nil))
		fmt.Fprintf(h, "%s\x00%c%s\n", rel, kind, sum)
		if present {
			entries[rel] = string([]byte{kind, exec}) + ":" + sum
		}
	}
	return hex.EncodeToString(h.Sum(nil)), entries, nil
}
