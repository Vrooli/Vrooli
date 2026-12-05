// Package snapshot implements the snapshot lifecycle commands of resource-kopia:
// create, list, restore, verify, expire, delete. Each resolves a repository by --repo
// (sourcing its passphrase + S3 creds from the credential authority) and routes through the single
// kexec seam. Secrets never appear in argv.
package snapshot

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/cmdutil"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/kexec"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/repoctx"
)

// Service wires the dependencies the snapshot commands need.
type Service struct {
	Runner   kexec.Runner
	Resolver repoctx.Resolver
	Out      io.Writer
}

func (s Service) out() io.Writer {
	if s.Out != nil {
		return s.Out
	}
	return os.Stdout
}

// Create takes a snapshot of a source path into a repository. Optional
// self-identifying metadata (--description, repeated --tags key:value, and
// --override-source) is passed straight through to kopia so a standalone
// `kopia snapshot list` can identify a snapshot's owner without the wrapping
// application running. None of these flags ever carry a secret.
func (s Service) Create(ctx context.Context, args []string) error {
	fs := cmdutil.NewFlagSet("snapshot create")
	repo := fs.String("repo", "", "Repository name (required)")
	path := fs.String("path", "", "Source path to snapshot (required)")
	description := fs.String("description", "", "Optional human description recorded on the snapshot")
	overrideSource := fs.String("override-source", "", "Optional stable source override (user@host:/path) recorded on the snapshot")
	var tags cmdutil.RepeatedFlag
	fs.Var(&tags, "tags", "Optional snapshot tag in key:value form; repeatable")
	jsonOut := fs.Bool("json", false, "Emit kopia's native JSON (includes the snapshot id)")
	if err := cmdutil.Parse(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*path) == "" {
		return fmt.Errorf("--path is required")
	}
	for _, tag := range tags {
		if !strings.Contains(tag, ":") {
			return fmt.Errorf("--tags %q must be in key:value form", tag)
		}
	}
	target, err := s.resolve(ctx, *repo)
	if err != nil {
		return err
	}
	argv := append(target.GlobalArgs(), "snapshot", "create", *path)
	if strings.TrimSpace(*description) != "" {
		argv = append(argv, "--description", *description)
	}
	if strings.TrimSpace(*overrideSource) != "" {
		argv = append(argv, "--override-source", *overrideSource)
	}
	for _, tag := range tags {
		argv = append(argv, "--tags", tag)
	}
	if *jsonOut {
		argv = append(argv, "--json")
	}
	return s.run(ctx, target, argv)
}

// List lists snapshots in a repository, optionally filtered by source path or
// tag set. Tag filters are the stable DBM identity: a source path changes with
// the host, staging root, and mountpoint, while dbm.owner/dbm.name tags do not.
func (s Service) List(ctx context.Context, args []string) error {
	fs := cmdutil.NewFlagSet("snapshot list")
	repo := fs.String("repo", "", "Repository name (required)")
	path := fs.String("path", "", "Optional source path filter")
	jsonOut := fs.Bool("json", false, "Emit kopia's native JSON")
	all := fs.Bool("all", false, "Include snapshots from every user and host")
	var tags cmdutil.RepeatedFlag
	fs.Var(&tags, "tags", "Optional tag filter in key:value form; repeatable")
	if err := cmdutil.Parse(fs, args); err != nil {
		return err
	}
	target, err := s.resolve(ctx, *repo)
	if err != nil {
		return err
	}
	argv := append(target.GlobalArgs(), "snapshot", "list")
	if strings.TrimSpace(*path) != "" {
		argv = append(argv, *path)
	}
	if *all {
		argv = append(argv, "--all")
	}
	for _, tag := range tags {
		if !strings.Contains(tag, ":") {
			return fmt.Errorf("--tags %q must be in key:value form", tag)
		}
		argv = append(argv, "--tags", tag)
	}
	if *jsonOut {
		argv = append(argv, "--json")
	}
	return s.run(ctx, target, argv)
}

// Restore restores a snapshot to a target directory.
func (s Service) Restore(ctx context.Context, args []string) error {
	fs := cmdutil.NewFlagSet("snapshot restore")
	repo := fs.String("repo", "", "Repository name (required)")
	snap := fs.String("snapshot", "", "Snapshot id to restore (required)")
	dest := fs.String("target", "", "Target directory to restore into (required)")
	if err := cmdutil.Parse(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*snap) == "" {
		return fmt.Errorf("--snapshot is required")
	}
	if strings.TrimSpace(*dest) == "" {
		return fmt.Errorf("--target is required")
	}
	target, err := s.resolve(ctx, *repo)
	if err != nil {
		return err
	}
	argv := append(target.GlobalArgs(), "snapshot", "restore", *snap, *dest)
	return s.run(ctx, target, argv)
}

// Browse restores a snapshot into a temporary directory and lists one
// directory level as JSON. Kopia does not expose a stable native browse command,
// so this wrapper keeps the resource surface honest while preserving DBM's lazy
// snapshot browser contract.
func (s Service) Browse(ctx context.Context, args []string) error {
	fs := cmdutil.NewFlagSet("snapshot browse")
	repo := fs.String("repo", "", "Repository name (required)")
	snap := fs.String("snapshot", "", "Snapshot id to browse (required)")
	path := fs.String("path", "", "Optional snapshot-relative directory path")
	jsonOut := fs.Bool("json", false, "Emit JSON entries")
	recursive := fs.Bool("recursive", false, "List all snapshot descendants")
	if err := cmdutil.Parse(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*snap) == "" {
		return fmt.Errorf("--snapshot is required")
	}
	if !*jsonOut {
		return fmt.Errorf("--json is required")
	}
	relPath, err := cleanBrowsePath(*path)
	if err != nil {
		return err
	}
	target, err := s.resolve(ctx, *repo)
	if err != nil {
		return err
	}
	policy := s.Resolver.StoragePolicy
	scratchRoot := policy.ScratchRoot()
	if scratchRoot != "" {
		release, err := policy.Guard(ctx, scratchRoot)
		if err != nil {
			return err
		}
		defer release()
		if err := os.MkdirAll(scratchRoot, 0o700); err != nil {
			return fmt.Errorf("create Kopia scratch root: %w", err)
		}
	}
	tmp, err := os.MkdirTemp(scratchRoot, "resource-kopia-browse-")
	if err != nil {
		return fmt.Errorf("create browse temp dir: %w", err)
	}
	defer func() { _ = removeRestoredTree(tmp) }()

	argv := append(target.GlobalArgs(), "snapshot", "restore", *snap, tmp)
	if err := s.runSilent(ctx, target, argv); err != nil {
		return err
	}
	var entries []browseEntry
	if *recursive {
		entries, err = listEntriesRecursive(tmp, relPath)
	} else {
		entries, err = listEntries(tmp, relPath)
	}
	if err != nil {
		return err
	}
	return cliout.NewCompactEncoder(s.out()).Encode(entries)
}

func listEntriesRecursive(root, relPath string) ([]browseEntry, error) {
	base := root
	if relPath != "" {
		base = filepath.Join(root, filepath.FromSlash(relPath))
	}
	var out []browseEntry
	err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == base {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		typ := "f"
		modeType := info.Mode().Type()
		if entry.IsDir() {
			typ = "d"
		} else if modeType&fs.ModeSymlink != 0 {
			typ = "l"
		} else if modeType != 0 {
			typ = "x"
		}
		size := info.Size()
		if typ != "f" {
			size = 0
		}
		out = append(out, browseEntry{Path: filepath.ToSlash(rel), Name: filepath.ToSlash(rel), SizeBytes: size, Type: typ, IsDir: typ == "d"})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("recursive browse path %q: %w", relPath, err)
	}
	return out, nil
}

// removeRestoredTree removes a restored snapshot tree. Kopia preserves source
// permissions, so read-only directories (0555) make a plain os.RemoveAll fail
// and leave the whole restored snapshot behind in the temp dir. Owner write
// and search bits are restored on every real directory first; symlinks are
// never followed.
func removeRestoredTree(root string) error {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if entry != nil && entry.IsDir() {
			if info, statErr := entry.Info(); statErr == nil {
				_ = os.Chmod(path, info.Mode().Perm()|0o700)
			}
		}
		return nil
	})
	return os.RemoveAll(root)
}

// Verify checks snapshot/content integrity. With --snapshot it verifies a
// single snapshot; otherwise it verifies the repository.
func (s Service) Verify(ctx context.Context, args []string) error {
	fs := cmdutil.NewFlagSet("snapshot verify")
	repo := fs.String("repo", "", "Repository name (required)")
	snap := fs.String("snapshot", "", "Optional snapshot id to verify")
	percent := fs.Float64("verify-files-percent", 0, "Percentage of files to fully read and verify")
	if err := cmdutil.Parse(fs, args); err != nil {
		return err
	}
	target, err := s.resolve(ctx, *repo)
	if err != nil {
		return err
	}
	argv := append(target.GlobalArgs(), "snapshot", "verify")
	if *percent > 0 {
		argv = append(argv, "--verify-files-percent", strconv.FormatFloat(*percent, 'f', -1, 64))
	}
	if strings.TrimSpace(*snap) != "" {
		argv = append(argv, *snap)
	}
	return s.run(ctx, target, argv)
}

// Expire applies a source's retention policy now, deleting the snapshots it no
// longer keeps. kopia otherwise expires only as a side effect of the next
// `snapshot create` for that source, so a freshly tightened policy would leave
// the backlog in place until another run. --path takes the exact kopia source
// (user@host:/path, or a local path); without --delete kopia only reports what
// would be removed. Blob space is reclaimed later by maintenance.
func (s Service) Expire(ctx context.Context, args []string) error {
	fs := cmdutil.NewFlagSet("snapshot expire")
	repo := fs.String("repo", "", "Repository name (required)")
	path := fs.String("path", "", "Source to expire (user@host:/path or local path; required)")
	del := fs.Bool("delete", false, "Actually delete expired snapshots (default: dry run)")
	if err := cmdutil.Parse(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*path) == "" {
		return fmt.Errorf("--path is required")
	}
	target, err := s.resolve(ctx, *repo)
	if err != nil {
		return err
	}
	argv := append(target.GlobalArgs(), "snapshot", "expire", *path)
	if *del {
		argv = append(argv, "--delete")
	}
	return s.run(ctx, target, argv)
}

// Delete deletes a snapshot. kopia requires explicit confirmation, so --delete
// is always passed.
func (s Service) Delete(ctx context.Context, args []string) error {
	fs := cmdutil.NewFlagSet("snapshot delete")
	repo := fs.String("repo", "", "Repository name (required)")
	snap := fs.String("snapshot", "", "Snapshot id to delete (required)")
	if err := cmdutil.Parse(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*snap) == "" {
		return fmt.Errorf("--snapshot is required")
	}
	target, err := s.resolve(ctx, *repo)
	if err != nil {
		return err
	}
	argv := append(target.GlobalArgs(), "snapshot", "delete", *snap, "--delete")
	return s.run(ctx, target, argv)
}

func (s Service) resolve(ctx context.Context, repo string) (repoctx.Target, error) {
	if strings.TrimSpace(repo) == "" {
		return repoctx.Target{}, fmt.Errorf("--repo is required")
	}
	return s.Resolver.Resolve(ctx, repo)
}

func (s Service) run(ctx context.Context, target repoctx.Target, argv []string) error {
	out, err := s.Runner.Run(ctx, kexec.Call{Args: argv, Env: target.Env})
	if err != nil {
		return err
	}
	if err := target.RetireLegacyPassphrase(); err != nil {
		return err
	}
	_, err = s.out().Write(cmdutil.EnsureTrailingNewline(out))
	return err
}

func (s Service) runSilent(ctx context.Context, target repoctx.Target, argv []string) error {
	_, err := s.Runner.Run(ctx, kexec.Call{Args: argv, Env: target.Env})
	if err == nil {
		err = target.RetireLegacyPassphrase()
	}
	return err
}

type browseEntry struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Type      string `json:"type"`
	IsDir     bool   `json:"isDir"`
}

func cleanBrowsePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || path == "." || path == "/" {
		return "", nil
	}
	path = strings.TrimPrefix(path, "/")
	clean := filepath.Clean(path)
	if clean == "." {
		return "", nil
	}
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("--path must be snapshot-relative")
	}
	return filepath.ToSlash(clean), nil
}

func listEntries(root, relPath string) ([]browseEntry, error) {
	dir := root
	if relPath != "" {
		dir = filepath.Join(root, filepath.FromSlash(relPath))
	}
	children, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("browse path %q not found", relPath)
		}
		return nil, fmt.Errorf("browse path %q: %w", relPath, err)
	}
	out := make([]browseEntry, 0, len(children))
	for _, child := range children {
		info, err := child.Info()
		if err != nil {
			return nil, fmt.Errorf("browse entry %q: %w", child.Name(), err)
		}
		entryRel := child.Name()
		if relPath != "" {
			entryRel = filepath.ToSlash(filepath.Join(relPath, child.Name()))
		}
		typ := "f"
		modeType := info.Mode().Type()
		if child.IsDir() {
			typ = "d"
		} else if modeType&fs.ModeSymlink != 0 {
			typ = "l"
		} else if modeType != 0 {
			typ = "x"
		}
		size := info.Size()
		if typ != "f" {
			size = 0
		}
		out = append(out, browseEntry{
			Path:      entryRel,
			Name:      entryRel,
			SizeBytes: size,
			Type:      typ,
			IsDir:     child.IsDir(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}
