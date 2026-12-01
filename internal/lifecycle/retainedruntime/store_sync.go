package retainedruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
)

func syncTree(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return syncDir(p)
		}
		return nil
	})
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
		h, e := fileHash(i.Path)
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
	selectionMu.Lock()
	defer selectionMu.Unlock()
	if e := ctx.Err(); e != nil {
		return Selection{}, e
	}
	if strings.TrimSpace(operation) == "" {
		return Selection{}, fmt.Errorf("operation ID required")
	}
	scope, e := s.scope(scenario, variant)
	if e != nil {
		return Selection{}, e
	}
	current, e := s.ReadSelection(scenario, variant)
	if e != nil {
		return Selection{}, e
	}
	if current.ReleaseID != expected {
		return Selection{}, ErrSelectionConflict
	}
	if id != "" {
		if _, e = s.Verify(ctx, scenario, variant, id); e != nil {
			return Selection{}, e
		}
	}
	for _, p := range []string{s.base, filepath.Dir(scope), scope} {
		if e = privateDir(p); e != nil {
			return Selection{}, e
		}
	}
	if e = ctx.Err(); e != nil {
		return Selection{}, e
	}
	previous := current.ReleaseID
	if id == current.ReleaseID {
		previous = current.PreviousReleaseID
	}
	sel := Selection{SchemaVersion: 1, Scenario: scenario, Variant: variant, ReleaseID: id, PreviousReleaseID: previous, OperationID: operation}
	if e = writeSelection(scope, sel); e != nil {
		return Selection{}, e
	}
	return sel, nil
}

// RollbackPrevious restores the retained release that was active before the
// current candidate was selected. Mutable source is never an automatic target.
// The candidate comparison makes crash recovery safe against a newer operator
// selection that arrived after the failed replacement.
func (s *Store) RollbackPrevious(ctx context.Context, scenario, variant, candidateID, operation string) (Selection, error) {
	selectionMu.Lock()
	defer selectionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if strings.TrimSpace(operation) == "" || candidateID == "" {
		return Selection{}, fmt.Errorf("candidate and rollback operation ID required")
	}
	scope, err := s.scope(scenario, variant)
	if err != nil {
		return Selection{}, err
	}
	current, err := s.ReadSelection(scenario, variant)
	if err != nil {
		return Selection{}, err
	}
	if current.ReleaseID != candidateID {
		return Selection{}, ErrSelectionConflict
	}
	if current.PreviousReleaseID == "" {
		return Selection{}, fmt.Errorf("no retained previous release available for rollback")
	}
	if _, err := s.Verify(ctx, scenario, variant, current.PreviousReleaseID); err != nil {
		return Selection{}, fmt.Errorf("verify previous retained release: %w", err)
	}
	for _, path := range []string{s.base, filepath.Dir(scope), scope} {
		if err = privateDir(path); err != nil {
			return Selection{}, err
		}
	}
	if err = ctx.Err(); err != nil {
		return Selection{}, err
	}
	selection := Selection{SchemaVersion: 1, Scenario: scenario, Variant: variant, ReleaseID: current.PreviousReleaseID, OperationID: operation}
	if err = writeSelection(scope, selection); err != nil {
		return Selection{}, err
	}
	return selection, nil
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
