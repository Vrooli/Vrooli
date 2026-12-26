package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/stagedmessages"
)

var errStageAlreadyApplied = errors.New("captured stage is already applied")

// applyCapturedWorktreeToIndex applies an already authorized queue snapshot.
// It never reads the worktree and publishes under Git's own index lock.
func (r *ExecGitRunner) applyCapturedWorktreeToIndex(ctx context.Context, repoDir string, entry reviewjobs.WorktreeQueueEntry) error {
	formatOutput, err := r.runIndexCommand(ctx, repoDir, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	format := strings.TrimSpace(string(formatOutput))
	files, err := stagedmessages.CapturedStageSnapshot(entry, format)
	if err != nil {
		return err
	}
	indexPath, err := r.resolveIndexPath(ctx, repoDir)
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(files))
	var before, after bytes.Buffer
	for _, file := range files {
		paths = append(paths, file.Path)
		if file.BeforeOID != "" {
			fmt.Fprintf(&before, "%s %s 0\t%s\x00", file.BeforeMode, file.BeforeOID, file.Path)
		}
		if file.AfterOID != "" {
			fmt.Fprintf(&after, "%s %s 0\t%s\x00", file.AfterMode, file.AfterOID, file.Path)
		}
	}
	width := 40
	if format == "sha256" {
		width = 64
	}
	err = editSharedIndex(ctx, indexPath, func(scratchPath string) error {
		scratch := r.withIndexFile(scratchPath)
		current, unrelatedBefore, err := scratch.readStageIndexPartitions(ctx, repoDir, paths)
		if err != nil {
			return err
		}
		if bytes.Equal(current, after.Bytes()) {
			return errStageAlreadyApplied
		}
		if !bytes.Equal(current, before.Bytes()) {
			return fmt.Errorf("selected index entries changed after queue capture: %w", stagedmessages.ErrConflict)
		}
		updates, err := indexInfoUpdates(after.Bytes(), paths, width)
		if err != nil {
			return err
		}
		if err := scratch.writeCapturedStageBlobs(ctx, repoDir, files); err != nil {
			return err
		}
		if _, err := scratch.runIndexCommand(ctx, repoDir, bytes.NewReader(updates), "update-index", "-z", "--index-info"); err != nil {
			return err
		}
		exact, unrelatedAfter, err := scratch.readStageIndexPartitions(ctx, repoDir, paths)
		if err != nil {
			return err
		}
		if !bytes.Equal(exact, after.Bytes()) {
			return fmt.Errorf("private index differs from the captured selection after staging")
		}
		if !bytes.Equal(unrelatedBefore, unrelatedAfter) {
			return fmt.Errorf("staging would alter unselected index entries: %w", stagedmessages.ErrConflict)
		}
		return nil
	})
	if errors.Is(err, errStageAlreadyApplied) {
		return nil
	}
	return err
}

// Store one copy of each captured blob with a single Git command. Scratch
// names are independent of worktree paths and filters must not change bytes.
func (r *ExecGitRunner) writeCapturedStageBlobs(ctx context.Context, repoDir string, files []stagedmessages.CapturedStageFile) error {
	seen := make(map[string]bool, len(files))
	blobs := make([]stagedmessages.CapturedStageFile, 0, len(files))
	for _, file := range files {
		if file.AfterOID != "" && !seen[file.AfterOID] {
			seen[file.AfterOID] = true
			blobs = append(blobs, file)
		}
	}
	if len(blobs) == 0 {
		return nil
	}
	dir, err := os.MkdirTemp("", "gct-stage-blobs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	if strings.ContainsAny(dir, "\r\n") {
		return fmt.Errorf("temporary path contains a line break")
	}
	var filenames strings.Builder
	for i, blob := range blobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		filename := filepath.Join(dir, fmt.Sprintf("%d", i))
		if err := os.WriteFile(filename, blob.After, 0o600); err != nil {
			return err
		}
		filenames.WriteString(filename)
		filenames.WriteByte('\n')
	}
	output, err := r.runIndexCommand(ctx, repoDir, strings.NewReader(filenames.String()), "hash-object", "-w", "--stdin-paths", "--no-filters")
	if err != nil {
		return err
	}
	oids := strings.Fields(string(output))
	if len(oids) != len(blobs) {
		return fmt.Errorf("Git did not confirm each captured blob")
	}
	for i, oid := range oids {
		if oid != blobs[i].AfterOID {
			return fmt.Errorf("written object differs from the captured blob")
		}
	}
	return nil
}

// Read both partitions from the same private index snapshot. Separate
// processes for the selected and unselected entries add no consistency.
func (r *ExecGitRunner) readStageIndexPartitions(ctx context.Context, dir string, paths []string) (selectedRows, otherRows []byte, err error) {
	all, err := r.runIndexCommand(ctx, dir, nil, "ls-files", "--stage", "-z")
	if err != nil {
		return nil, nil, err
	}
	selected := make(map[string]bool, len(paths))
	for _, path := range paths {
		selected[path] = true
	}
	for len(all) > 0 {
		entry, rest, found := bytes.Cut(all, []byte{0})
		_, path, valid := bytes.Cut(entry, []byte{'\t'})
		if !found || !valid {
			return nil, nil, fmt.Errorf("malformed index entry")
		}
		if selected[string(path)] {
			selectedRows = append(selectedRows, entry...)
			selectedRows = append(selectedRows, 0)
		} else {
			otherRows = append(otherRows, entry...)
			otherRows = append(otherRows, 0)
		}
		all = rest
	}
	return selectedRows, otherRows, nil
}
