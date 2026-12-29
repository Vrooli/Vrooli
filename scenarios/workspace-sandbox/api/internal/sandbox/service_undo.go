package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"

	"workspace-sandbox/internal/diff"
	"workspace-sandbox/internal/types"
)

// service_undo.go: putting back what an approval changed.
//
// The archive holds the patch that was applied and the content it left behind.
// Undo rebuilds the earlier content from those two in a private folder, checks
// that every file is still exactly as the approval left it, and only then
// writes. It works on files alone: a commit made in between stays in history,
// and the undone files show up as ordinary uncommitted changes.

// fileState is one path before or after the approval.
type fileState struct {
	path    string
	present bool
	content []byte
	mode    os.FileMode
}

func (f fileState) fingerprint() types.FileFingerprint {
	if !f.present {
		return types.FileFingerprint{Path: f.path}
	}
	return types.FileFingerprint{Path: f.path, SHA256: diff.HashPatch(string(f.content)), Mode: fingerprintMode(f.mode)}
}

type undoStep struct{ before, after fileState }

// undoPlan is what is left to put back. A file already back at its earlier
// state needs nothing, which is also how an interrupted undo is finished.
type undoPlan struct {
	root    string
	archive *types.DiffArchive
	steps   []undoStep
}

// Undo puts back every file the approval changed.
func (s *Service) Undo(ctx context.Context, req *types.UndoRequest) (*types.UndoResult, error) {
	if req == nil {
		return nil, types.NewValidationError("request", "request body is required")
	}
	release, err := s.lockUnprepared(ctx, req.SandboxID)
	if err != nil {
		return nil, err
	}
	defer release()
	sandbox, err := s.Get(ctx, req.SandboxID)
	if err != nil {
		return nil, err
	}
	plan, err := s.planUndo(ctx, sandbox)
	if err != nil {
		return nil, err
	}
	if plan.archive.UndoneAt != nil {
		return &types.UndoResult{SandboxID: sandbox.ID, Restored: []string{}, UndoneAt: *plan.archive.UndoneAt}, nil
	}
	restored, err := plan.run()
	if err != nil {
		return nil, err
	}
	at := s.clock.Now().UTC()
	if err := s.archiveRepo.MarkUndone(ctx, sandbox.ID, at, req.Actor); err != nil {
		return nil, fmt.Errorf("the files are back, but the record is missing; ask again to finish: %w", err)
	}
	s.logAuditEvent(ctx, sandbox, "undone", req.Actor, "", map[string]interface{}{
		"restored": restored, "patchSha256": plan.archive.UnifiedDiffSHA256,
	})
	return &types.UndoResult{SandboxID: sandbox.ID, Restored: restored, UndoneAt: at}, nil
}

// CheckUndo says whether Undo would work now.
func (s *Service) CheckUndo(ctx context.Context, id uuid.UUID) (*types.UndoState, error) {
	sandbox, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	state := &types.UndoState{SandboxID: id}
	plan, err := s.planUndo(ctx, sandbox)
	var refused *types.UndoRefusedError
	switch {
	case errors.As(err, &refused):
		state.Reason, state.ChangedFiles = refused.Reason, refused.ChangedFiles
	case err != nil:
		return nil, err
	case plan.archive.UndoneAt != nil:
		state.Reason, state.UndoneAt = "This change was already undone.", plan.archive.UndoneAt
	default:
		state.CanUndo = true
	}
	return state, nil
}

func refuseUndo(reason string, files ...string) error {
	return &types.UndoRefusedError{Reason: reason, ChangedFiles: files}
}

// planUndo decides everything before anything is written.
func (s *Service) planUndo(ctx context.Context, sandbox *types.Sandbox) (*undoPlan, error) {
	if s.archiveRepo == nil || s.blobs == nil {
		return nil, refuseUndo("No copy of the earlier files is kept here, so this cannot be undone.")
	}
	archive, err := s.archiveRepo.Get(ctx, sandbox.ID)
	if err != nil {
		return nil, err
	}
	if archive == nil && sandbox.ApprovedAt != nil {
		return nil, refuseUndo("The saved copy of this change is gone, so it cannot be undone.")
	}
	if archive == nil || archive.SandboxStatus != types.StatusApproved {
		return nil, refuseUndo("This change was never kept, so there is nothing to undo.")
	}
	plan := &undoPlan{root: sandbox.ScopePath, archive: archive}
	if archive.UndoneAt != nil {
		return plan, nil
	}
	if archive.ArchiveState != types.ArchiveStateComplete {
		return nil, refuseUndo("No copy of the earlier files was made, so this cannot be undone.")
	}
	if err := s.requireWholeApproval(ctx, sandbox, archive); err != nil {
		return nil, err
	}
	steps, err := s.undoSteps(ctx, sandbox, archive)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, step := range steps {
		now, info, err := fingerprintAtWithInfo(plan.root, step.after.path, 0)
		switch {
		case err == nil && now == step.before.fingerprint():
		case err == nil && now == step.after.fingerprint():
			if info != nil {
				// Applying a patch may have changed permissions a patch cannot
				// carry. If the undo is taken back, these are the ones to keep.
				step.after.mode = info.Mode()
			}
			plan.steps = append(plan.steps, step)
		default:
			// Unreadable, replaced by a folder or edited: not ours to overwrite.
			changed = append(changed, step.after.path)
		}
	}
	if len(changed) > 0 {
		return nil, changedSince(changed)
	}
	return plan, nil
}

func changedSince(files []string) error {
	sort.Strings(files)
	return refuseUndo("Changed since: "+strings.Join(files, ", ")+". Nothing was undone.", files...)
}

// requireWholeApproval refuses when parts of the sandbox were applied earlier
// on their own. The archive holds only the last part, and half an undo is worse
// than none.
func (s *Service) requireWholeApproval(ctx context.Context, sandbox *types.Sandbox, archive *types.DiffArchive) error {
	applied, err := s.repo.GetPendingChangeFiles(ctx, sandbox.ProjectRoot, []uuid.UUID{sandbox.ID})
	if err != nil {
		return fmt.Errorf("read applied files: %w", err)
	}
	covered := make(map[string]bool, len(archive.Files))
	for _, file := range archive.Files {
		covered[filepath.Join(sandbox.ScopePath, file.Path)] = true
	}
	for _, change := range applied {
		path := change.FilePath
		if !filepath.IsAbs(path) {
			path = filepath.Join(sandbox.ScopePath, path)
		}
		if change.ProvenanceState == string(types.ProvenanceFileStateApplied) && !covered[path] {
			return refuseUndo("This change was kept in several parts, so it cannot be undone in one go.")
		}
	}
	return nil
}

// undoSteps rebuilds both sides of every file from the retained bytes.
func (s *Service) undoSteps(ctx context.Context, sandbox *types.Sandbox, archive *types.DiffArchive) ([]undoStep, error) {
	id := uuidText(sandbox.ID)
	patch, err := s.blobs.Get(ctx, id, archive.UnifiedDiffSHA256)
	if err != nil {
		return nil, fmt.Errorf("read approved patch: %w", err)
	}
	staging, err := os.MkdirTemp("", "workspace-sandbox-undo-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	// Patch paths start at the project, archive paths at the scope.
	scope := filepath.Join(staging, filepath.FromSlash(scopePathPrefix(sandbox)))
	if err := os.MkdirAll(scope, 0o700); err != nil {
		return nil, err
	}

	steps := make([]undoStep, 0, len(archive.Files))
	for _, entry := range archive.Files {
		if !filepath.IsLocal(entry.Path) || entry.BlobSHA256 == "" {
			return nil, fmt.Errorf("archived file %q has no usable content", entry.Path)
		}
		content, err := s.blobs.Get(ctx, id, entry.BlobSHA256)
		if err != nil {
			return nil, fmt.Errorf("read archived file %q: %w", entry.Path, err)
		}
		kept := fileState{path: entry.Path, present: true, content: content, mode: os.FileMode(entry.FileMode)}
		gone := fileState{path: entry.Path}
		if entry.ChangeType == types.ChangeTypeDeleted {
			steps = append(steps, undoStep{before: kept, after: gone})
			continue
		}
		if err := writeState(scope, kept); err != nil {
			return nil, fmt.Errorf("stage %q: %w", entry.Path, err)
		}
		steps = append(steps, undoStep{before: gone, after: kept})
	}
	if err := diff.NewPatcher(s.starter).ReverseIn(ctx, staging, string(patch)); err != nil {
		return nil, fmt.Errorf("rebuild earlier files: %w", err)
	}
	for i, entry := range archive.Files {
		if entry.ChangeType != types.ChangeTypeModified {
			continue
		}
		content, info, err := diff.ReadFileBytes(scope, entry.Path)
		if err != nil {
			return nil, fmt.Errorf("rebuild %q: %w", entry.Path, err)
		}
		steps[i].before = fileState{path: entry.Path, present: true, content: content, mode: earlierMode(steps[i].after.mode, info.Mode())}
	}
	return steps, nil
}

// earlierMode keeps the file's own permissions and takes from the patch only
// what a patch can carry: whether it is a link, and whether it can be run.
func earlierMode(after, patched os.FileMode) os.FileMode {
	if patched&os.ModeSymlink != 0 {
		return patched
	}
	mode := after.Perm()
	if after&os.ModeSymlink != 0 {
		mode = 0o644
	}
	if patched.Perm()&0o111 == 0 {
		return mode &^ 0o111
	}
	return mode | (mode&0o444)>>2
}

// run writes the plan. Each file is looked at once more right before its write.
// If one cannot be put back, the ones already written return to the kept state.
func (p *undoPlan) run() ([]string, error) {
	restored := make([]string, 0, len(p.steps))
	for i, step := range p.steps {
		now, err := fingerprintAt(p.root, step.after.path)
		if err == nil && now != step.after.fingerprint() {
			err = changedSince([]string{step.after.path})
		}
		if err == nil {
			err = writeState(p.root, step.before)
		}
		if err != nil {
			for j := i - 1; j >= 0; j-- {
				if back := writeState(p.root, p.steps[j].after); back != nil {
					err = errors.Join(err, fmt.Errorf("%s stayed undone: %w", p.steps[j].after.path, back))
				}
			}
			return nil, err
		}
		restored = append(restored, step.after.path)
	}
	sort.Strings(restored)
	return restored, nil
}

// writeState makes one path look like state. The new content replaces the old in
// one step, and no path can lead out of root.
func writeState(rootPath string, state fileState) error {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if !state.present {
		if err := root.Remove(state.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// Folders the change left empty go with it, as in Git.
		for dir := filepath.Dir(state.path); dir != "."; dir = filepath.Dir(dir) {
			if root.Remove(dir) != nil {
				break
			}
		}
		return nil
	}
	if err := root.MkdirAll(filepath.Dir(state.path), 0o755); err != nil {
		return err
	}
	next := filepath.Join(filepath.Dir(state.path), ".undo-"+uuid.NewString())
	if state.mode&os.ModeSymlink != 0 {
		err = root.Symlink(string(state.content), next)
	} else {
		err = root.WriteFile(next, state.content, state.mode.Perm())
		if err == nil {
			err = root.Chmod(next, state.mode.Perm())
		}
	}
	if err == nil {
		err = root.Rename(next, state.path)
	}
	if err != nil {
		_ = root.Remove(next)
	}
	return err
}
