package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

// TestWriteWorkflowSummaryFile_RoundTrip_NoPathDoubling pins the canonical
// path contract: WriteWorkflowSummaryFile(project, wf, preferredRel)
// followed by reading back through filepath.Join(project.FolderPath,
// returned-relPath) must yield the same on-disk file.
//
// Before the fix, preferredRel was treated as relative to
// ProjectWorkflowsDir (project_root/workflows) while WorkflowIndex.FilePath
// is project-root-relative. Every Update fed the previously-stored
// FilePath back in, so paths doubled ("workflows/workflows/...") on each
// round-trip and the canonical file kept moving deeper into the tree.
func TestWriteWorkflowSummaryFile_RoundTrip_NoPathDoubling(t *testing.T) {
	dir := t.TempDir()
	project := &database.ProjectIndex{
		ID:         uuid.New(),
		Name:       "Demo",
		FolderPath: dir,
	}
	id := uuid.New()
	wf := &basapi.WorkflowSummary{
		Id:             id.String(),
		ProjectId:      project.ID.String(),
		Name:           "Smoke",
		FolderPath:     "/demo",
		Version:        1,
		FlowDefinition: &basworkflows.WorkflowDefinitionV2{},
	}

	abs1, rel1, err := WriteWorkflowSummaryFile(project, wf, "")
	if err != nil {
		t.Fatalf("initial write: %v", err)
	}
	if !strings.HasPrefix(filepath.ToSlash(rel1), "workflows/") {
		t.Errorf("rel must be project-root-relative with leading workflows/, got %q", rel1)
	}
	if _, err := os.Stat(abs1); err != nil {
		t.Errorf("initial file does not exist at returned abs %q: %v", abs1, err)
	}
	// Hydrate path resolution: project.FolderPath + rel must equal abs.
	if got := filepath.Join(project.FolderPath, filepath.FromSlash(rel1)); got != abs1 {
		t.Errorf("path round-trip mismatch:\n  abs:           %s\n  joinFromRel:   %s", abs1, got)
	}

	// Now do an update: feed the previously-returned rel back in as
	// preferredRel. This is exactly what UpdateWorkflow does.
	wf.Version = 2
	abs2, rel2, err := WriteWorkflowSummaryFile(project, wf, rel1)
	if err != nil {
		t.Fatalf("update write: %v", err)
	}
	if rel1 != rel2 {
		t.Errorf("rel must be stable across updates; got %q then %q", rel1, rel2)
	}
	if abs1 != abs2 {
		t.Errorf("abs must be stable across updates; got %q then %q", abs1, abs2)
	}

	// Path doubling regression: there must NOT be a workflows/workflows
	// directory under project root.
	doubled := filepath.Join(project.FolderPath, "workflows", "workflows")
	if _, err := os.Stat(doubled); err == nil {
		t.Errorf("path doubling regressed: %s should not exist", doubled)
	}
}

func TestWriteWorkflowSummaryFile_PreferredRelClean(t *testing.T) {
	// Mildly malformed preferredRel ("./workflows/foo.json", with
	// leading dot or backslash variations) must normalize cleanly
	// rather than spawning an extra "./" segment in the abs path.
	dir := t.TempDir()
	project := &database.ProjectIndex{ID: uuid.New(), Name: "P", FolderPath: dir}
	wf := &basapi.WorkflowSummary{
		Id: uuid.New().String(), ProjectId: project.ID.String(),
		Name: "W", FolderPath: "/",
		FlowDefinition: &basworkflows.WorkflowDefinitionV2{},
	}

	_, rel, err := WriteWorkflowSummaryFile(project, wf, "./workflows/manual.workflow.json")
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if rel != "workflows/manual.workflow.json" {
		t.Errorf("preferredRel should normalize; got %q", rel)
	}
}

func TestRemoveWorkflowFilesUsesProjectRootIndexAndRemovesVersionSnapshots(t *testing.T) {
	dir := t.TempDir()
	project := &database.ProjectIndex{ID: uuid.New(), Name: "Delete path", FolderPath: dir}
	wf := &basapi.WorkflowSummary{
		Id: uuid.NewString(), ProjectId: project.ID.String(), Name: "Delete me", FolderPath: "/",
		Version: 1, FlowDefinition: &basworkflows.WorkflowDefinitionV2{},
	}
	absPath, indexPath, err := WriteWorkflowSummaryFile(project, wf, "")
	if err != nil {
		t.Fatalf("write workflow: %v", err)
	}
	if err := persistWorkflowVersionSnapshot(project, wf); err != nil {
		t.Fatalf("write workflow version: %v", err)
	}
	index := &database.WorkflowIndex{ID: uuid.MustParse(wf.Id), ProjectID: &project.ID, FilePath: indexPath}
	if err := removeWorkflowFiles(project, index); err != nil {
		t.Fatalf("remove indexed workflow files: %v", err)
	}
	if _, err := os.Stat(absPath); !os.IsNotExist(err) {
		t.Fatalf("workflow file remains after deletion: %v", err)
	}
	if _, err := os.Stat(workflowVersionsDir(project.FolderPath, index.ID)); !os.IsNotExist(err) {
		t.Fatalf("workflow version snapshots remain after deletion: %v", err)
	}
}

// An execution read must not rewrite authored bytes or substitute a generated
// workflow ID for the one selected by the caller.
func TestGetWorkflowDoesNotSyncFromDisk(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		name, source string
		mismatch     bool
	}{
		{"canonical", "", false},
		{"ordered source without embedded identity", `{"nodes":[{"id":"first","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`, false},
		{"index points to different source", `{"id":"` + uuid.NewString() + `","name":"other","flowDefinition":{"nodes":[]}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := &database.ProjectIndex{ID: uuid.New(), Name: "P", FolderPath: t.TempDir()}
			wf := &basapi.WorkflowSummary{Id: id.String(), ProjectId: project.ID.String(), Name: "W", FolderPath: "/", Version: 3, FlowDefinition: &basworkflows.WorkflowDefinitionV2{}}
			path, rel, err := WriteWorkflowSummaryFile(project, wf, "")
			require.NoError(t, err)
			if tc.source != "" {
				require.NoError(t, os.WriteFile(path, []byte(tc.source), 0600))
			}
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			n := countFiles(t, project.FolderPath)
			svc := &WorkflowService{repo: &pathRepository{project: project, workflowFile: rel}}
			got, readErr := svc.GetWorkflow(t.Context(), id)
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, before, after, "read rewrote the source")
			require.Equal(t, n, countFiles(t, project.FolderPath))
			if tc.mismatch {
				require.Error(t, readErr)
				require.Nil(t, got)
			} else {
				require.NoError(t, readErr)
				require.Equal(t, id.String(), got.GetId())
				require.Equal(t, project.ID.String(), got.GetProjectId())
			}
		})
	}
}

func countFiles(t *testing.T, root string) int {
	t.Helper()
	var n int
	if err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			n++
		}
		return nil
	}); err != nil {
		t.Fatalf("walk: %v", err)
	}
	return n
}

func TestOrderedWorkflowSourceAndTypedPersistence(t *testing.T) {
	project := &database.ProjectIndex{ID: uuid.New(), FolderPath: t.TempDir()}
	id := uuid.New().String()
	prefix := `{"id":"` + id + `","name":"ordered","flow_definition":{"nodes":[{"id":"one","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"https://example.test/"}}},{"id":"two","action":{"type":"ACTION_TYPE_ASSERT","assert":{}}}]`
	source := prefix + `}}`
	disconnected := prefix + `,"edges":[]}}`
	path := filepath.Join(project.FolderPath, "source.json")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := ReadWorkflowSummaryFile(context.Background(), project, path)
	if err != nil || len(read.GetFlowDefinition().GetEdges()) != 1 {
		t.Fatalf("read source: %v, %v", read, err)
	}
	input, err := inspectWorkflow([]byte(source), "source.json")
	if err != nil {
		t.Fatal(err)
	}
	converted, err := input.summary(project.ID, nil)
	if err != nil || len(converted.GetFlowDefinition().GetEdges()) != 1 {
		t.Fatalf("convert source: %v, %v", converted, err)
	}
	bad, err := inspectWorkflow([]byte(disconnected), "source.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.summary(project.ID, nil); err == nil {
		t.Fatal("converted disconnected source")
	}
	converted.FlowDefinition.Edges = nil
	if err := WriteWorkflowInPlace(path, converted); err == nil {
		t.Fatal("wrote disconnected definition")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != source {
		t.Fatal("changed original on rejection")
	}
	if _, _, err := WriteWorkflowSummaryFile(project, converted, ""); err == nil {
		t.Fatal("serialized typed graph without required edges")
	}
	if err := os.WriteFile(path, []byte(disconnected), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadWorkflowSummaryFile(context.Background(), project, path); err == nil {
		t.Fatal("read disconnected source")
	}
}

func TestNormalizeOrderedAdhocRequest(t *testing.T) {
	for _, key := range []string{"flow_definition", "flowDefinition"} {
		source := `{"` + key + `":{"nodes":[{"id":"one","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"https://example.test/"}}},{"id":"two","action":{"type":"ACTION_TYPE_ASSERT","assert":{}}}]}}`
		raw, err := NormalizeExecuteAdhocRequest([]byte(source))
		if err != nil || !strings.Contains(string(raw), `"edges":[{"source":"one","target":"two"}]`) {
			t.Fatalf("%s: %s, %v", key, raw, err)
		}
	}
	if _, err := NormalizeExecuteAdhocRequest([]byte(`{"flowDefinition":{},"flow_definition":{}}`)); err == nil {
		t.Fatal("two conflicting documents")
	}
}

func TestReadWorkflowSummaryFilePreservesTypedNodeSettings(t *testing.T) {
	project := &database.ProjectIndex{ID: uuid.New(), FolderPath: t.TempDir()}
	path := filepath.Join(project.FolderPath, "click.json")
	for _, flag := range []bool{false, true} {
		raw := fmt.Sprintf(`{"metadata":{"name":"Test"},"nodes":[{"id":"n1","action":{"type":"ACTION_TYPE_CLICK","click":{"selector":".target"}},"execution_settings":{"continue_on_error":%t}}],"edges":[]}`, flag)
		require.NoError(t, os.WriteFile(path, []byte(raw), 0600))
		loaded, err := ReadWorkflowSummaryFile(t.Context(), project, path)
		require.NoError(t, err)
		def := loaded.GetFlowDefinition()
		require.Equal(t, "Test", def.GetMetadata().GetName())
		require.Len(t, def.Nodes, 1)
		require.Equal(t, "n1", def.Nodes[0].Id)
		require.Equal(t, ".target", def.Nodes[0].GetAction().GetClick().GetSelector())
		require.NotNil(t, def.Nodes[0].GetExecutionSettings().ContinueOnError)
		require.Equal(t, flag, def.Nodes[0].GetExecutionSettings().GetContinueOnError())
	}
	require.NoError(t, os.WriteFile(path, []byte(`{"nodes":[{"id":"n1","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"https://example.com","unexpected":true}}}]}`), 0600))
	_, err := ReadWorkflowSummaryFile(t.Context(), project, path)
	require.Error(t, err)
}
