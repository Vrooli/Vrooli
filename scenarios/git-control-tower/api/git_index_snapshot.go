package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"git-control-tower/internal/gitpaths"
)

// CandidateIndex is a private, byte-for-byte snapshot of a repository's
// shared index. Its file is kept beside the source index so Git index
// extensions that refer to sibling shared-index files continue to resolve.
type CandidateIndex struct {
	Path            string
	Paths           []string
	ExpectedEntries []byte
}

func (i CandidateIndex) Close() error {
	if strings.TrimSpace(i.Path) == "" {
		return nil
	}
	var errs []error
	for _, path := range []string{i.Path, i.Path + ".lock"} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("remove private candidate index: %w", errors.Join(errs...))
	}
	return nil
}

// CandidateIndexRunner is implemented by production Git adapters that can
// create and bind an isolated index. Other runners retain the serialized path.
type CandidateIndexRunner interface {
	CaptureCandidateIndex(context.Context, string) (CandidateIndex, error)
	CaptureCandidateIndexPaths(context.Context, string, []string, string) (CandidateIndex, error)
	WithCandidateIndex(string) GitRunner
}

type CandidateIndexReconciler interface {
	ReconcileCandidateIndexPaths(context.Context, string, CandidateIndex) error
}

type candidateIndexPath interface{ CandidateIndexPath() string }

func (r *ExecGitRunner) CandidateIndexPath() string {
	if r == nil {
		return ""
	}
	return r.indexFile
}

func (r *ExecGitRunner) WithCandidateIndex(path string) GitRunner {
	return r.withIndexFile(path)
}

func (r *ExecGitRunner) CaptureCandidateIndex(ctx context.Context, repoDir string) (CandidateIndex, error) {
	indexPath, err := r.resolveIndexPath(ctx, repoDir)
	if err != nil {
		return CandidateIndex{}, err
	}
	return snapshotCandidateIndexFile(indexPath)
}

func (r *ExecGitRunner) resolveIndexPath(ctx context.Context, repoDir string) (string, error) {
	cmd := exec.CommandContext(ctx, r.gitPath(), "-C", repoDir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	r.bindIndex(cmd)
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("resolve repository index path: %w", err)
	}
	indexPath := strings.TrimSpace(string(output))
	if indexPath == "" || !filepath.IsAbs(indexPath) {
		return "", fmt.Errorf("git returned an invalid index path")
	}
	return indexPath, nil
}

func (r *ExecGitRunner) CaptureCandidateIndexPaths(ctx context.Context, repoDir string, paths []string, baseHead string) (CandidateIndex, error) {
	if err := gitpaths.ValidateRepositoryRelativePaths(paths); err != nil {
		return CandidateIndex{}, fmt.Errorf("invalid candidate path selection: %w", err)
	}
	paths = slices.Clone(paths)
	slices.Sort(paths)
	indexPath, err := r.resolveIndexPath(ctx, repoDir)
	if err != nil {
		return CandidateIndex{}, err
	}
	candidate, err := createEmptyCandidateIndex(indexPath)
	if err != nil {
		return CandidateIndex{}, err
	}
	fail := func(cause error) (CandidateIndex, error) {
		_ = candidate.Close()
		return CandidateIndex{}, cause
	}
	candidateRunner := r.withIndexFile(candidate.Path)
	base := strings.TrimSpace(baseHead)
	readTreeArgs := []string{"read-tree", base}
	if base == "" {
		readTreeArgs = []string{"read-tree", "--empty"}
	}
	if _, err := candidateRunner.runIndexCommand(ctx, repoDir, nil, readTreeArgs...); err != nil {
		return fail(fmt.Errorf("initialize private candidate index: %w", err))
	}
	indexEntries, err := r.ReadStagedSelection(ctx, repoDir, paths)
	if err != nil {
		return fail(fmt.Errorf("read selected staged entries: %w", err))
	}
	updates, err := indexInfoUpdates(indexEntries, paths, r.objectIDWidth(ctx, repoDir))
	if err != nil {
		return fail(err)
	}
	if len(updates) > 0 {
		if _, err := candidateRunner.runIndexCommand(ctx, repoDir, bytes.NewReader(updates), "update-index", "-z", "--index-info"); err != nil {
			return fail(fmt.Errorf("apply selected entries to private index: %w", err))
		}
	}
	candidate.Paths = paths
	candidate.ExpectedEntries = bytes.Clone(indexEntries)
	return candidate, nil
}

// ReconcileCandidateIndexPaths updates only the committed selection in the
// shared index. It first proves those entries still match the private-index
// snapshot, preserving any unrelated paths staged while checks were running.
func (r *ExecGitRunner) ReconcileCandidateIndexPaths(ctx context.Context, repoDir string, candidate CandidateIndex) error {
	if len(candidate.Paths) == 0 {
		return fmt.Errorf("candidate path selection is required for index reconciliation")
	}
	indexPath, err := r.resolveIndexPath(ctx, repoDir)
	if err != nil {
		return err
	}
	candidateRunner := r.withIndexFile(candidate.Path)
	committedEntries, err := candidateRunner.ReadStagedSelection(ctx, repoDir, candidate.Paths)
	if err != nil {
		return fmt.Errorf("read committed candidate index: %w", err)
	}
	objectIDWidth := r.objectIDWidth(ctx, repoDir)
	return editSharedIndex(ctx, indexPath, func(scratchPath string) error {
		scratchRunner := r.withIndexFile(scratchPath)
		currentEntries, err := scratchRunner.ReadStagedSelection(ctx, repoDir, candidate.Paths)
		if err != nil {
			return fmt.Errorf("read shared index before reconciliation: %w", err)
		}
		updates, err := candidateIndexReconciliationUpdates(candidate.ExpectedEntries, currentEntries, committedEntries, candidate.Paths, objectIDWidth)
		if err != nil {
			return fmt.Errorf("prepare shared index reconciliation: %w", err)
		}
		if _, err := scratchRunner.runIndexCommand(ctx, repoDir, bytes.NewReader(updates), "update-index", "-z", "--index-info"); err != nil {
			return fmt.Errorf("reconcile committed paths in shared index: %w", err)
		}
		return nil
	})
}

// editSharedIndex holds Git's lock from the original read through publication.
// A failed edit remains private, and other Git writers cannot overwrite the
// selected entries between their verification and the reconciled write.
func editSharedIndex(ctx context.Context, indexPath string, edit func(string) error) error {
	lockPath := indexPath + ".lock"
	indexLockCleanupMu.Lock()
	if _, active := activeIndexLocks[lockPath]; active {
		indexLockCleanupMu.Unlock()
		return fmt.Errorf("shared Git index already has an active edit")
	}
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		indexLockCleanupMu.Unlock()
		return fmt.Errorf("lock shared Git index: %w", err)
	}
	info, err := lock.Stat()
	if err != nil {
		_ = lock.Close()
		_ = os.Remove(lockPath)
		indexLockCleanupMu.Unlock()
		return err
	}
	activeIndexLocks[lockPath] = struct{}{}
	indexLockCleanupMu.Unlock()
	ownLockPath := func() bool {
		current, err := os.Lstat(lockPath)
		return err == nil && os.SameFile(info, current)
	}
	defer func() {
		_ = lock.Close()
		indexLockCleanupMu.Lock()
		defer indexLockCleanupMu.Unlock()
		delete(activeIndexLocks, lockPath)
		if ownLockPath() {
			_ = os.Remove(lockPath)
		}
	}()
	sourceInfo, err := os.Lstat(indexPath)
	if err != nil {
		return err
	}
	if !sourceInfo.Mode().IsRegular() {
		return fmt.Errorf("shared Git index is not a regular file")
	}
	scratch, err := snapshotCandidateIndexFile(indexPath)
	if err != nil {
		return err
	}
	defer scratch.Close()
	if err := edit(scratch.Path); err != nil {
		return err
	}
	next, err := os.Open(scratch.Path)
	if err != nil {
		return err
	}
	defer next.Close()
	if _, err := io.Copy(lock, next); err != nil {
		return err
	}
	if err := lock.Chmod(sourceInfo.Mode().Perm()); err != nil {
		return err
	}
	if err := lock.Sync(); err != nil {
		return err
	}
	if err := lock.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !ownLockPath() {
		return fmt.Errorf("shared Git index lock changed before publication")
	}
	return os.Rename(lockPath, indexPath)
}

// ReadStagedSelection reads literal path names, full object IDs, modes and
// index stages in one bounded command. Callers bind absent paths separately.
func (r *ExecGitRunner) ReadStagedSelection(ctx context.Context, repoDir string, paths []string) ([]byte, error) {
	if err := gitpaths.ValidateRepositoryRelativePaths(paths); err != nil {
		return nil, err
	}
	args := append([]string{"--literal-pathspecs", "ls-files", "--stage", "-z", "--"}, paths...)
	return r.runIndexCommand(ctx, repoDir, nil, args...)
}

func candidateIndexReconciliationUpdates(expectedEntries, currentEntries, committedEntries []byte, paths []string, objectIDWidth int) ([]byte, error) {
	if !bytes.Equal(currentEntries, expectedEntries) {
		return nil, fmt.Errorf("selected shared index entries changed after candidate capture")
	}
	return indexInfoUpdates(committedEntries, paths, objectIDWidth)
}

func (r *ExecGitRunner) objectIDWidth(ctx context.Context, repoDir string) int {
	cmd := exec.CommandContext(ctx, r.gitPath(), "-C", repoDir, "rev-parse", "--show-object-format")
	if output, err := cmd.Output(); err == nil && strings.TrimSpace(string(output)) == "sha256" {
		return 64
	}
	return 40
}

func createEmptyCandidateIndex(sourceIndex string) (CandidateIndex, error) {
	file, err := os.CreateTemp(filepath.Dir(sourceIndex), "gct-candidate-index-")
	if err != nil {
		return CandidateIndex{}, fmt.Errorf("create private candidate index: %w", err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return CandidateIndex{}, fmt.Errorf("close private candidate index: %w", err)
	}
	return CandidateIndex{Path: path}, nil
}

func indexInfoUpdates(output []byte, paths []string, objectIDWidth int) ([]byte, error) {
	if objectIDWidth != 40 && objectIDWidth != 64 {
		return nil, fmt.Errorf("repository object format is unsupported")
	}
	selected := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		selected[path] = struct{}{}
	}
	type stageEntry struct{ mode, oid string }
	entries := make(map[string]stageEntry, len(paths))
	for _, record := range bytes.Split(output, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		separator := bytes.IndexByte(record, '\t')
		if separator < 0 {
			return nil, fmt.Errorf("parse selected staged index entry")
		}
		fields := strings.Fields(string(record[:separator]))
		path := string(record[separator+1:])
		if len(fields) != 3 || fields[2] != "0" || len(fields[1]) != objectIDWidth {
			return nil, fmt.Errorf("selected staged index contains an unresolved entry")
		}
		if _, ok := selected[path]; !ok {
			return nil, fmt.Errorf("Git returned an unselected staged path")
		}
		if _, duplicate := entries[path]; duplicate {
			return nil, fmt.Errorf("selected staged index contains duplicate paths")
		}
		entries[path] = stageEntry{mode: fields[0], oid: fields[1]}
	}
	var updates bytes.Buffer
	zeroOID := strings.Repeat("0", objectIDWidth)
	for _, path := range paths {
		entry, exists := entries[path]
		if !exists {
			updates.WriteString("0 ")
			updates.WriteString(zeroOID)
		} else {
			updates.WriteString(entry.mode)
			updates.WriteByte(' ')
			updates.WriteString(entry.oid)
		}
		updates.WriteByte('\t')
		updates.WriteString(path)
		updates.WriteByte(0)
	}
	return updates.Bytes(), nil
}

func (r *ExecGitRunner) runIndexCommand(ctx context.Context, repoDir string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, r.gitPath(), readArgs(repoDir, args...)...)
	r.bindIndex(cmd)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var stdout limitedBuffer
	stdout.limit = 64 << 20
	var stderr limitedBuffer
	stderr.limit = 16 << 10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git index command failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.exceeded {
		return nil, fmt.Errorf("git index command output exceeded its limit")
	}
	return stdout.Bytes(), nil
}

func snapshotCandidateIndexFile(indexPath string) (CandidateIndex, error) {
	source, err := os.Open(indexPath)
	if err != nil {
		return CandidateIndex{}, fmt.Errorf("open repository index snapshot: %w", err)
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return CandidateIndex{}, fmt.Errorf("inspect repository index snapshot: %w", err)
	}
	if !info.Mode().IsRegular() {
		return CandidateIndex{}, fmt.Errorf("repository index is not a regular file")
	}
	candidate, err := os.CreateTemp(filepath.Dir(indexPath), "gct-candidate-index-")
	if err != nil {
		return CandidateIndex{}, fmt.Errorf("create private candidate index: %w", err)
	}
	path := candidate.Name()
	cleanup := func(cause error) (CandidateIndex, error) {
		_ = candidate.Close()
		_ = os.Remove(path)
		return CandidateIndex{}, cause
	}
	if _, err := io.Copy(candidate, source); err != nil {
		return cleanup(fmt.Errorf("copy repository index snapshot: %w", err))
	}
	if err := candidate.Sync(); err != nil {
		return cleanup(fmt.Errorf("sync private candidate index: %w", err))
	}
	if err := candidate.Close(); err != nil {
		_ = os.Remove(path)
		return CandidateIndex{}, fmt.Errorf("close private candidate index: %w", err)
	}
	return CandidateIndex{Path: path}, nil
}
