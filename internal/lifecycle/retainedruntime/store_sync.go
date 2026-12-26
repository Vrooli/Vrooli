package retainedruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/vrooli/vrooli/internal/config"
)

// stageRuntime owns a unique private tree. scan supplied every ancestor
// before its children and rejected symlink ancestors. Only the final release
// rename is shared, so staging files need no separate publication locks.
func stageRuntime(ctx context.Context, source, root string, entries []entry, syncDirectory func(string) error) error {
	files := make([]entry, 0, len(entries))
	var dirs [][]entry
	for _, x := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch x.Kind {
		case "dir":
			if err := os.Mkdir(filepath.Join(root, x.Path), 0700); err != nil {
				return err
			}
			depth := strings.Count(x.Path, "/")
			for len(dirs) <= depth {
				dirs = append(dirs, nil)
			}
			dirs[depth] = append(dirs[depth], x)
		case "symlink":
			if err := os.Symlink(x.Target, filepath.Join(root, x.Path)); err != nil {
				return err
			}
		case "file":
			files = append(files, x)
		}
	}
	buffers := sync.Pool{New: func() any { return new([32 << 10]byte) }}
	copyFile := func(x entry) error {
		return config.WriteOwnedFileAtomicStreamLocked(filepath.Join(root, x.Path), os.FileMode(x.Mode), func(w io.Writer) error {
			buf := buffers.Get().(*[32 << 10]byte)
			defer buffers.Put(buf)
			actual, err := hashFile(filepath.Join(source, x.Path), w, buf[:])
			if err != nil {
				return err
			}
			if actual != x.SHA256 {
				return fmt.Errorf("source changed during capture: %s", x.Path)
			}
			return nil
		})
	}
	if err := stageBatch(ctx, files, copyFile); err != nil {
		return err
	}
	// Restore restrictive modes only after writing all children. Each directory
	// must acknowledge its final entries and mode before its parent is synced.
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := stageBatch(ctx, dirs[i], func(x entry) error {
			path := filepath.Join(root, x.Path)
			if err := os.Chmod(path, os.FileMode(x.Mode)); err != nil {
				return err
			}
			return syncDirectory(path)
		}); err != nil {
			return err
		}
	}
	return nil
}

// Overlap independent syncs without opening an unbounded number of files.
// Stop starting work on error and join all writers before stage cleanup.
func stageBatch(ctx context.Context, entries []entry, apply func(entry) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	jobs := make(chan entry)
	// Each worker holds at most a source and a destination file.
	const maxTransfers = 16
	for range min(len(entries), maxTransfers) {
		wg.Go(func() {
			for x := range jobs {
				if ctx.Err() != nil {
					return
				}
				if err := apply(x); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
queue:
	for _, x := range entries {
		select {
		case <-ctx.Done():
			break queue
		case jobs <- x:
		}
	}
	close(jobs)
	wg.Wait()
	return context.Cause(ctx)
}

// A failed or duplicate capture may already have restored read-only modes.
// Restore owner traversal and deletion rights, parent first, confined to the
// unpublished tree. A failure during creation can leave some paths absent.
func discardStage(stage string, entries []entry) error {
	root, err := os.OpenRoot(stage)
	if err != nil {
		return err
	}
	for _, x := range entries {
		if x.Kind != "dir" || x.Mode&0o700 == 0o700 {
			continue
		}
		if err := root.Chmod(filepath.Join("runtime", x.Path), 0o700); err != nil && !os.IsNotExist(err) {
			return errors.Join(err, root.Close())
		}
	}
	return errors.Join(root.Close(), os.RemoveAll(stage))
}

func (s *Store) Verify(ctx context.Context, scenario, variant, id string) (Release, error) {
	var out Release
	scope, e := s.scope(scenario, variant)
	if e != nil {
		return out, e
	}
	if !ids.MatchString(id) {
		return out, fmt.Errorf("invalid release ID")
	}
	dir := filepath.Join(scope, id)
	if e = realPath(dir); e != nil {
		return out, e
	}
	for _, p := range []string{s.base, filepath.Dir(scope), scope, dir} {
		st, err := os.Lstat(p)
		if err != nil {
			return out, err
		}
		if !st.IsDir() || st.Mode().Perm() != 0o700 {
			return out, fmt.Errorf("nonprivate release directory: %s", p)
		}
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return out, e
	}
	if len(entries) != 2 || entries[0].Name() != "manifest.json" || entries[1].Name() != "runtime" {
		return out, fmt.Errorf("unexpected release entries")
	}
	st, e := os.Lstat(filepath.Join(dir, "manifest.json"))
	if e != nil {
		return out, e
	}
	if !st.Mode().IsRegular() || st.Mode().Perm() != 0o600 {
		return out, fmt.Errorf("invalid manifest mode")
	}
	raw, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if e != nil {
		return out, e
	}
	if digest(raw) != id {
		return out, fmt.Errorf("manifest content identity mismatch")
	}
	var m manifest
	if e = decode(raw, &m); e != nil {
		return out, e
	}
	if !filepath.IsAbs(m.SourceDir) || filepath.Clean(m.SourceDir) != m.SourceDir || m.SchemaVersion != 1 || m.Scenario != scenario || m.Variant != variant || m.ProvenanceLimitation != limitation || m.Closure.Version != 1 || len(m.Closure.Paths) == 0 || strings.TrimSpace(m.Closure.StateContract) == "" || m.BuildIdentity == "" || !ids.MatchString(m.ServiceManifestSHA256) {
		return out, fmt.Errorf("manifest scope or schema mismatch")
	}
	runtime := filepath.Join(dir, "runtime")
	st, e = os.Lstat(runtime)
	if e != nil {
		return out, e
	}
	if !st.IsDir() || st.Mode().Perm() != 0o700 {
		return out, fmt.Errorf("invalid runtime root")
	}
	children, e := os.ReadDir(runtime)
	if e != nil {
		return out, e
	}
	paths := []string{}
	for _, child := range children {
		paths = append(paths, child.Name())
	}
	files, e := scan(ctx, runtime, paths, nil)
	if e != nil {
		return out, e
	}
	if !reflect.DeepEqual(files, m.Files) {
		return out, fmt.Errorf("runtime tree differs from manifest")
	}
	if e = checkLinks(runtime, files); e != nil {
		return out, e
	}
	for _, i := range m.Interpreters {
		st, e := os.Lstat(i.Path)
		if e != nil {
			return out, e
		}
		h, e := hashFile(i.Path, nil, nil)
		if e != nil {
			return out, e
		}
		if h != i.SHA256 || uint32(st.Mode().Perm()) != i.Mode || !st.Mode().IsRegular() {
			return out, fmt.Errorf("interpreter changed: %s", i.Command)
		}
	}
	closureDigest, e := m.artifactClosureDigest()
	if e != nil {
		return out, e
	}
	return Release{SourceDir: m.SourceDir, ID: id, Scenario: scenario, Variant: variant, RuntimeDir: runtime, BuildIdentity: m.BuildIdentity, SourceRuntimeIdentity: m.SourceRuntimeIdentity, StateContract: m.Closure.StateContract, ServiceManifestSHA256: m.ServiceManifestSHA256, Interpreters: m.Interpreters, Paths: append([]string(nil), m.Closure.Paths...), ProvenanceLimitation: m.ProvenanceLimitation, artifactClosureDigest: closureDigest}, nil
}

// ReadSelection reads the intent pointer, not a health or integrity receipt.
// Consumers must Verify its nonempty ReleaseID before using any runtime bytes.
func (s *Store) ReadSelection(scenario, variant string) (Selection, error) {
	scope, e := s.scope(scenario, variant)
	if e != nil {
		return Selection{}, e
	}
	p := filepath.Join(scope, "selection.json")
	if e = realPath(p); e != nil {
		return Selection{}, e
	}
	b, e := os.ReadFile(p)
	if os.IsNotExist(e) {
		return Selection{SchemaVersion: 1, Scenario: scenario, Variant: variant}, nil
	}
	if e != nil {
		return Selection{}, e
	}
	st, e := os.Lstat(p)
	if e != nil {
		return Selection{}, e
	}
	if !st.Mode().IsRegular() || st.Mode().Perm() != 0o600 {
		return Selection{}, fmt.Errorf("invalid selection file mode")
	}
	var sel Selection
	if e = decode(b, &sel); e != nil {
		return sel, e
	}
	if sel.SchemaVersion != 1 || sel.Scenario != scenario || sel.Variant != variant ||
		(sel.ReleaseID != "" && !ids.MatchString(sel.ReleaseID)) ||
		(sel.PreviousReleaseID != "" && !ids.MatchString(sel.PreviousReleaseID)) ||
		sel.ReleaseID != "" && sel.ReleaseID == sel.PreviousReleaseID {
		return Selection{}, fmt.Errorf("invalid selection")
	}
	return sel, nil
}

// Select requires the caller's cross-process scenario lock. CAS compares IDs,
// including the empty working-source selection. It never launches anything.
func (s *Store) Select(ctx context.Context, scenario, variant, id, expected, operation string) (Selection, error) {
	change, err := s.SelectBound(ctx, scenario, variant, id, expected, operation, nil)
	return change.after, err
}

// SelectionChange is an in-memory receipt issued only after a successful CAS.
// It preserves the exact pointer a still-serving runtime was launched with.
type SelectionChange struct {
	before, after Selection
	stateContract string
}

// RetainedReplacement excludes working source and re-selection of identical bytes.
func (c SelectionChange) RetainedReplacement() bool {
	return c.before.ReleaseID != "" && c.after.ReleaseID != "" && c.before.ReleaseID != c.after.ReleaseID
}

// SelectBound lets the lifecycle owner check the verified candidate against its
// current launch policy without hashing the entire release a second time.
// The binding check must not change selections.
func (s *Store) SelectBound(ctx context.Context, scenario, variant, id, expected, operation string, bind func(Release) error) (SelectionChange, error) {
	if e := ctx.Err(); e != nil {
		return SelectionChange{}, e
	}
	if strings.TrimSpace(operation) == "" {
		return SelectionChange{}, fmt.Errorf("operation ID required")
	}
	scope, e := s.scope(scenario, variant)
	if e != nil {
		return SelectionChange{}, e
	}
	current, e := s.ReadSelection(scenario, variant)
	if e != nil {
		return SelectionChange{}, e
	}
	if current.ReleaseID != expected {
		return SelectionChange{}, ErrSelectionConflict
	}
	var release Release
	if id != "" {
		if release, e = s.Verify(ctx, scenario, variant, id); e != nil {
			return SelectionChange{}, e
		}
		if bind != nil {
			if e = bind(release); e != nil {
				return SelectionChange{}, e
			}
		}
	}
	// Hashing and owner checks need no process-wide lock. Compare the full
	// snapshot again before committing, including the selecting operation.
	selectionMu.Lock()
	defer selectionMu.Unlock()
	latest, e := s.ReadSelection(scenario, variant)
	if e != nil {
		return SelectionChange{}, e
	}
	if latest != current {
		return SelectionChange{}, ErrSelectionConflict
	}
	for _, p := range []string{s.base, filepath.Dir(scope), scope} {
		if e = privateDir(p); e != nil {
			return SelectionChange{}, e
		}
	}
	if e = ctx.Err(); e != nil {
		return SelectionChange{}, e
	}
	previous := current.ReleaseID
	if id == current.ReleaseID {
		previous = current.PreviousReleaseID
	}
	sel := Selection{SchemaVersion: 1, Scenario: scenario, Variant: variant, ReleaseID: id, PreviousReleaseID: previous, OperationID: operation}
	if e = writeSelection(scope, sel); e != nil {
		return SelectionChange{}, e
	}
	return SelectionChange{before: current, after: sel, stateContract: release.StateContract}, nil
}

// RollbackPrevious restores intent only. The caller holds the scenario lock.
// An operator reselecting even the same candidate supersedes this receipt.
// Never synthesize a new selection identity for the prior serving process.
func (s *Store) RollbackPrevious(ctx context.Context, change SelectionChange, bind func(Release) error) (Selection, error) {
	if !change.RetainedReplacement() || strings.TrimSpace(change.before.OperationID) == "" || bind == nil {
		return Selection{}, fmt.Errorf("rollback requires a retained replacement, prior operation identity and binding check")
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	scenario, variant := change.after.Scenario, change.after.Variant
	scope, err := s.scope(scenario, variant)
	if err != nil {
		return Selection{}, err
	}
	prior, err := s.Verify(ctx, scenario, variant, change.before.ReleaseID)
	if err != nil {
		return Selection{}, fmt.Errorf("verify previous retained release: %w", err)
	}
	if prior.StateContract != change.stateContract {
		return Selection{}, fmt.Errorf("retained releases have different state contracts")
	}
	if err := bind(prior); err != nil {
		return Selection{}, fmt.Errorf("validate previous runtime binding: %w", err)
	}
	selectionMu.Lock()
	defer selectionMu.Unlock()
	current, err := s.ReadSelection(scenario, variant)
	if err != nil {
		return Selection{}, err
	}
	if current != change.after {
		return Selection{}, ErrSelectionConflict
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if err := writeSelection(scope, change.before); err != nil {
		return Selection{}, err
	}
	return change.before, nil
}

func writeSelection(scope string, selection Selection) error {
	b, e := json.Marshal(selection)
	if e != nil {
		return e
	}
	if e = config.WriteOwnedFileDurable(filepath.Join(scope, "selection.json"), b, 0o600); e != nil {
		return e
	}
	return nil
}

// Previous is the pre-CAS selection, including its original launch provenance.
func (c SelectionChange) Previous() Selection { return c.before }

// ResumeChange reconstructs the rollback receipt after controller loss. The
// caller proves the prior generation and holds the scenario lock. The mutable
// pointer must still belong to the same candidate and operation.
func (s *Store) ResumeChange(ctx context.Context, prior Selection, candidateID, operationID string) (SelectionChange, error) {
	if prior.SchemaVersion != 1 || !ids.MatchString(prior.ReleaseID) || prior.OperationID == "" ||
		prior.PreviousReleaseID != "" && (!ids.MatchString(prior.PreviousReleaseID) || prior.PreviousReleaseID == prior.ReleaseID) ||
		operationID == "" || prior.ReleaseID == candidateID {
		return SelectionChange{}, ErrSelectionConflict
	}
	current, err := s.ReadSelection(prior.Scenario, prior.Variant)
	if err != nil {
		return SelectionChange{}, err
	}
	if current.OperationID != operationID || current.ReleaseID != candidateID || current.PreviousReleaseID != prior.ReleaseID {
		return SelectionChange{}, ErrSelectionConflict
	}
	release, err := s.Verify(ctx, prior.Scenario, prior.Variant, candidateID)
	if err != nil {
		return SelectionChange{}, err
	}
	return SelectionChange{before: prior, after: current, stateContract: release.StateContract}, nil
}
