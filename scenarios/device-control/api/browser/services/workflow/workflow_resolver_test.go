package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

func TestValidateAndNormalizePath(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantErr    bool
		wantResult string
	}{
		{
			name:       "simple path",
			input:      "actions/test.json",
			wantErr:    false,
			wantResult: "actions/test.json",
		},
		{
			name:       "path with leading slash",
			input:      "/actions/test.json",
			wantErr:    false,
			wantResult: "actions/test.json",
		},
		{
			name:       "path with leading spaces",
			input:      "  actions/test.json  ",
			wantErr:    false,
			wantResult: "actions/test.json",
		},
		{
			name:    "empty path",
			input:   "",
			wantErr: true,
		},
		{
			name:    "whitespace only",
			input:   "   ",
			wantErr: true,
		},
		{
			name:    "path traversal attempt",
			input:   "../../../etc/passwd",
			wantErr: true,
		},
		{
			name:    "path traversal in middle",
			input:   "actions/../../../etc/passwd",
			wantErr: true,
		},
		{
			name:       "path with leading slash stripped becomes relative",
			input:      "/etc/passwd",
			wantErr:    false,
			wantResult: "etc/passwd", // Leading slash stripped, becomes valid relative path
		},
		{
			name:    "dot only",
			input:   ".",
			wantErr: true,
		},
		{
			name:       "nested path",
			input:      "flows/subdir/flow.workflow.json",
			wantErr:    false,
			wantResult: "flows/subdir/flow.workflow.json",
		},
		{
			name:       "path with backslash (windows style on linux)",
			input:      "actions\\test.json",
			wantErr:    false,
			wantResult: "actions\\test.json", // Backslash not converted on Linux (only forward slashes)
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := validateAndNormalizePath(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Errorf("validateAndNormalizePath(%q) expected error, got nil", tt.input)
				}
				return
			}
			if err != nil {
				t.Errorf("validateAndNormalizePath(%q) unexpected error: %v", tt.input, err)
				return
			}
			if result != tt.wantResult {
				t.Errorf("validateAndNormalizePath(%q) = %q, want %q", tt.input, result, tt.wantResult)
			}
		})
	}
}

func TestResolveFromFilesystemRoot(t *testing.T) {
	// Create a temporary directory for testing
	tmpDir := t.TempDir()

	// Create a test workflow file
	actionsDir := filepath.Join(tmpDir, "actions")
	if err := os.MkdirAll(actionsDir, 0o755); err != nil {
		t.Fatalf("Failed to create actions dir: %v", err)
	}

	workflowID := uuid.New().String()
	workflowContent := `{
  "id": "` + workflowID + `",
  "name": "test-workflow",
  "description": "A test workflow",
  "version": 1,
  "definition_v2": {
    "nodes": [],
    "edges": []
  }
}`
	workflowPath := filepath.Join(actionsDir, "test.workflow.json")
	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0o644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	// Create a WorkflowService with nil repo (not needed for filesystem resolution)
	svc := &WorkflowService{}

	tests := []struct {
		name         string
		projectRoot  string
		workflowPath string
		wantErr      bool
		wantName     string
	}{
		{
			name:         "valid workflow file",
			projectRoot:  tmpDir,
			workflowPath: "actions/test.workflow.json",
			wantErr:      false,
			wantName:     "test-workflow",
		},
		{
			name:         "non-existent file",
			projectRoot:  tmpDir,
			workflowPath: "actions/nonexistent.json",
			wantErr:      true,
		},
		{
			name:         "relative project root rejected",
			projectRoot:  "relative/path",
			workflowPath: "actions/test.workflow.json",
			wantErr:      true,
		},
		{
			name:         "path traversal blocked",
			projectRoot:  tmpDir,
			workflowPath: "../etc/passwd",
			wantErr:      true,
		},
	}

	ctx := context.Background()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := svc.GetWorkflowByProjectPath(ctx, uuid.Nil, tt.workflowPath, tt.projectRoot)
			if tt.wantErr {
				if err == nil {
					t.Errorf("GetWorkflowByProjectPath() expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Errorf("GetWorkflowByProjectPath() unexpected error: %v", err)
				return
			}
			if result == nil {
				t.Error("GetWorkflowByProjectPath() returned nil workflow")
				return
			}
			if result.Name != tt.wantName {
				t.Errorf("GetWorkflowByProjectPath() got name %q, want %q", result.Name, tt.wantName)
			}
		})
	}
}

func TestResolveFromFilesystemRoot_NestedPaths(t *testing.T) {
	// Test nested directory structures
	tmpDir := t.TempDir()

	// Create nested structure: actions/common/dismiss-tutorial.workflow.json
	nestedDir := filepath.Join(tmpDir, "actions", "common")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatalf("Failed to create nested dir: %v", err)
	}

	workflowID := uuid.New().String()
	workflowContent := `{
  "id": "` + workflowID + `",
  "name": "dismiss-tutorial",
  "description": "Dismisses the tutorial modal",
  "version": 1,
  "definition_v2": {
    "nodes": [],
    "edges": []
  }
}`
	workflowPath := filepath.Join(nestedDir, "dismiss-tutorial.workflow.json")
	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0o644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	svc := &WorkflowService{}
	ctx := context.Background()

	result, err := svc.GetWorkflowByProjectPath(ctx, uuid.Nil, "actions/common/dismiss-tutorial.workflow.json", tmpDir)
	if err != nil {
		t.Fatalf("GetWorkflowByProjectPath() unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("GetWorkflowByProjectPath() returned nil workflow")
	}
	if result.Name != "dismiss-tutorial" {
		t.Errorf("GetWorkflowByProjectPath() got name %q, want 'dismiss-tutorial'", result.Name)
	}
}

func TestWorkflowPathContainmentSharedAcrossResolverCallers(t *testing.T) {
	root := t.TempDir()
	workflowJSON := `{"id":"` + uuid.NewString() + `","name":"shared-path-proof","definition_v2":{"nodes":[],"edges":[]}}`
	for _, dir := range []string{filepath.Join(root, "actions"), filepath.Join(root, "workflows")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "child.workflow.json"), []byte(workflowJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	svc := &WorkflowService{}
	ctx := context.Background()
	caller := uuid.New()
	indexed := &pathRepository{project: &database.ProjectIndex{ID: uuid.New(), FolderPath: root}}
	callers := []struct {
		name string
		call func(requested string) (string, error)
	}{
		{
			name: "project workflow directory",
			call: func(requested string) (string, error) {
				got, err := (&WorkflowService{repo: indexed}).GetWorkflowByProjectPath(ctx, caller, requested, "")
				if err != nil {
					return "", err
				}
				return got.GetName(), nil
			},
		},
		{
			name: "filesystem root",
			call: func(requested string) (string, error) {
				got, err := svc.GetWorkflowByProjectPath(ctx, uuid.Nil, requested, filepath.Join(root, "actions"))
				if err != nil {
					return "", err
				}
				return got.GetName(), nil
			},
		},
	}
	for _, caller := range callers {
		t.Run(caller.name, func(t *testing.T) {
			if got, err := caller.call("child.workflow.json"); err != nil || got != "shared-path-proof" {
				t.Fatalf("valid workflow = %q, %v; want shared-path-proof", got, err)
			}
			if _, err := caller.call("../outside.workflow.json"); err == nil || err.Error() != `invalid workflow path: "../outside.workflow.json"` {
				t.Fatalf("traversal error = %v; want stable invalid workflow path error", err)
			}
		})
	}
}

type pathRepository struct {
	database.Repository
	project               *database.ProjectIndex
	workflowFile          string
	lookupErr, projectErr error
}

func (r *pathRepository) GetWorkflow(ctx context.Context, id uuid.UUID) (*database.WorkflowIndex, error) {
	if r.lookupErr != nil {
		return nil, r.lookupErr
	}
	return &database.WorkflowIndex{ID: id, ProjectID: &r.project.ID, FilePath: r.workflowFile}, nil
}
func (r *pathRepository) GetProject(ctx context.Context, id uuid.UUID) (*database.ProjectIndex, error) {
	return r.project, r.projectErr
}

func TestSubflowSourceBoundary(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()
	data := []byte(`{"nodes":[{"id":"first","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`)
	for _, dir := range []string{root, external} {
		if err := os.WriteFile(filepath.Join(dir, "step.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	repo := &pathRepository{project: &database.ProjectIndex{ID: uuid.New(), FolderPath: root}, lookupErr: database.ErrNotFound}
	s := &WorkflowService{repo: repo}
	read := func() string {
		child, err := s.GetWorkflowByProjectPath(t.Context(), uuid.New(), "step.json", root)
		if err != nil || child.GetProjectId() != "" || child.GetId() == "" {
			t.Fatalf("path-only child got %v error %v", child, err)
		}
		return child.Id
	}
	if read() != read() {
		t.Fatal("child identity changed during invocation")
	}
	repo.lookupErr = errors.New("busy")
	if _, err := s.GetWorkflowByProjectPath(t.Context(), uuid.New(), "step.json", root); !errors.Is(err, repo.lookupErr) {
		t.Fatal("failed caller lookup used ad hoc root")
	}
	repo.lookupErr = nil
	repo.projectErr = database.ErrNotFound
	if _, err := s.GetWorkflowByProjectPath(t.Context(), uuid.New(), "step.json", root); !errors.Is(err, repo.projectErr) {
		t.Fatal("missing project used ad hoc root")
	}
	repo.lookupErr = database.ErrNotFound
	if err := os.Symlink(external, filepath.Join(root, "redirect")); err != nil {
		t.Skip(err)
	}
	if _, err := s.GetWorkflowByProjectPath(t.Context(), uuid.New(), "redirect/step.json", root); err == nil {
		t.Fatal("subflow escaped its root")
	}
}
