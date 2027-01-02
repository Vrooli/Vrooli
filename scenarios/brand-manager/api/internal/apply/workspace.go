package apply

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"brand-manager/internal/appfiles"
)

// fsWorkspace is the production Workspace: it reads and writes files inside
// scenario directories under a single scenarios root (e.g. the repo's
// `scenarios/` directory). Every method confirms the resolved path stays under
// the target scenario's directory, so a crafted scenario name or relative path
// can never escape the tree.
type fsWorkspace struct {
	root string
}

// NewFSWorkspace constructs the production Workspace rooted at scenariosRoot —
// the directory that contains one subdirectory per scenario.
func NewFSWorkspace(scenariosRoot string) Workspace {
	return &fsWorkspace{root: filepath.Clean(scenariosRoot)}
}

var _ Workspace = (*fsWorkspace)(nil)

func (w *fsWorkspace) ScenarioExists(_ context.Context, scenario string) (bool, error) {
	dir, err := w.scenarioDir(scenario)
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat scenario dir: %w", err)
	}
	return info.IsDir(), nil
}

func (w *fsWorkspace) ReadFile(_ context.Context, scenario, rel string) ([]byte, error) {
	root, err := w.open(scenario)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := root.ReadFile(rel)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}

func (w *fsWorkspace) open(scenario string) (*os.Root, error) {
	dir, err := w.scenarioDir(scenario)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

func (w *fsWorkspace) Publish(scenario string, files map[string][]byte, validate, record func() error) error {
	root, err := w.open(scenario)
	if err != nil {
		return err
	}
	defer root.Close()
	names := slices.Sorted(maps.Keys(files))
	for _, name := range names {
		if !fs.ValidPath(name) || name == "." || files[name] == nil {
			return ErrInvalidApply{Field: "file", Reason: "invalid app file"}
		}
	}
	return appfiles.CommitAndRecord(root, names, files, validate, record)
}

// scenarioDir resolves and validates the directory for a scenario, rejecting a
// name that contains path separators or traversal segments.
func (w *fsWorkspace) scenarioDir(scenario string) (string, error) {
	clean := strings.TrimSpace(scenario)
	if clean == "" {
		return "", ErrInvalidApply{Field: "scenario_name", Reason: "required"}
	}
	if clean != filepath.Base(clean) || clean == "." || clean == ".." {
		return "", ErrInvalidApply{Field: "scenario_name", Reason: "must be a bare scenario name"}
	}
	return filepath.Join(w.root, clean), nil
}
