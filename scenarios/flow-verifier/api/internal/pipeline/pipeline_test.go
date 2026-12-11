package pipeline

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flow-verifier/internal/flows/kinds/temporal/layout"
	"flow-verifier/internal/flows/kinds/temporal/model"
	"flow-verifier/internal/testkit"
)

type memFS struct {
	files map[string][]byte
}

func (m *memFS) MkdirAll(string, os.FileMode) error { return nil }
func (m *memFS) WriteFile(p string, data []byte, _ os.FileMode) error {
	m.files[p] = data
	return nil
}

func (m *memFS) ReadFile(p string) ([]byte, error) {
	v, ok := m.files[p]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
	}
	return v, nil
}

func TestModeIdentifiersAreDistinct(t *testing.T) {
	if ModeGenerate == ModeCheck {
		t.Fatal("ModeGenerate and ModeCheck must be distinct")
	}
}

func TestRunAttachesFlowIdentityToPreflightFailure(t *testing.T) {
	root := t.TempDir()
	first := model.Flow{
		FlowID: "first.flow",
		Layout: layout.Layout{
			BaseDir:        "first/flow",
			TransitionPath: "first/flow/transition.go",
			TestPath:       "first/flow/flow_test.go",
		},
	}
	second := model.Flow{
		FlowID: "second.flow",
		Layout: layout.Layout{
			BaseDir:        "second/flow",
			TransitionPath: "second/flow/transition.go",
			TestPath:       "second/flow/flow_test.go",
		},
	}
	for _, rel := range []string{first.Layout.TransitionPath, first.Layout.TestPath} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("// fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	err := Run(context.Background(), Options{Root: root, Flows: []model.Flow{first, second}, Mode: ModeCheck})
	if err == nil {
		t.Fatal("expected second flow preflight to fail")
	}
	var flowErr *flowExecutionError
	if !errors.As(err, &flowErr) {
		t.Fatalf("expected flowExecutionError, got %T: %v", err, err)
	}
	if flowErr.flowID != second.FlowID {
		t.Fatalf("flow error identity = %q, want %q", flowErr.flowID, second.FlowID)
	}
}

func TestRunReportsMissingNamedTraceCoverageBeforeGeneration(t *testing.T) {
	flow := testkit.MustCompile(t, testkit.ValidRawContract())
	flow.Traces = nil
	err := Run(context.Background(), Options{Root: t.TempDir(), Flows: []model.Flow{flow}, Mode: ModeGenerate})
	if err == nil || !strings.Contains(err.Error(), "missing events: [") || !strings.Contains(err.Error(), flow.Events[0].ID) {
		t.Fatalf("expected missing named trace coverage and event ID, got %v", err)
	}
}

func TestCheckPreservesStaleModelForReview(t *testing.T) {
	root := t.TempDir()
	flow := testkit.MustCompile(t, testkit.ValidRawContract())
	modelPath := filepath.Join(root, flow.Layout.ModelPath)
	if err := os.MkdirAll(filepath.Dir(modelPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelPath, []byte("// stale model"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := buildOutputPlan(context.Background(), root, flow, "fixture", nil, ModeCheck, osFileSystem{})
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("expected stale model error, got %v", err)
	}
	current, err := os.ReadFile(modelPath)
	if err != nil || string(current) != "// stale model" {
		t.Fatalf("check changed stale model: %q, %v", current, err)
	}
}

func TestAssertFreshReportsMissingArtifact(t *testing.T) {
	m := &memFS{files: map[string][]byte{}}
	err := AssertFresh(m, "/gen/model.qnt", []byte("(* model *)"), "demo.flow")
	if err == nil {
		t.Fatal("expected error when artifact is missing")
	}
	fe, ok := AsFreshnessError(err)
	if !ok {
		t.Fatalf("expected *FreshnessError, got %T: %v", err, err)
	}
	if fe.Kind != FreshnessMissing {
		t.Fatalf("expected FreshnessMissing, got %q", fe.Kind)
	}
	if len(fe.Missing) != 1 || fe.Missing[0] != "model.qnt" {
		t.Fatalf("expected Missing=[model.qnt], got %v", fe.Missing)
	}
	if fe.FlowID != "demo.flow" {
		t.Fatalf("expected FlowID=demo.flow, got %q", fe.FlowID)
	}
	// Error() still mentions the flow id so CLI output stays informative.
	if !strings.Contains(err.Error(), "demo.flow") {
		t.Fatalf("error message should include flow id, got: %v", err)
	}
}

func TestAssertFreshReportsStaleArtifact(t *testing.T) {
	m := &memFS{files: map[string][]byte{"/gen/model.qnt": []byte("old")}}
	err := AssertFresh(m, "/gen/model.qnt", []byte("new"), "demo.flow")
	if err == nil {
		t.Fatal("expected error when artifact is stale")
	}
	fe, ok := AsFreshnessError(err)
	if !ok {
		t.Fatalf("expected *FreshnessError, got %T: %v", err, err)
	}
	if fe.Kind != FreshnessStale {
		t.Fatalf("expected FreshnessStale, got %q", fe.Kind)
	}
	if len(fe.Stale) != 1 || fe.Stale[0] != "model.qnt" {
		t.Fatalf("expected Stale=[model.qnt], got %v", fe.Stale)
	}
}

func TestAssertFreshHappyPath(t *testing.T) {
	want := []byte("identical")
	m := &memFS{files: map[string][]byte{"/gen/model.qnt": want}}
	if err := AssertFresh(m, "/gen/model.qnt", want, "demo.flow"); err != nil {
		t.Fatalf("AssertFresh should accept identical content, got: %v", err)
	}
}

func TestUnreadableArtifactRecordsInputFailure(t *testing.T) {
	root := t.TempDir()
	const file = "generated/model.qnt"
	reader := &unreadableOutput{path: filepath.Join(root, file)}
	flow := model.Flow{FlowID: "demo.flow"}
	err := applyOutputPlan(reader, root, flow.FlowID, ModeCheck, []OutputFile{{Path: file}})
	if !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), file) {
		t.Fatalf("check returned %v, want a permission error naming %s", err, file)
	}
	rec := &capturingRecorder{}
	if err := recordPerFlow(t.Context(), rec, []model.Flow{flow}, nil, ModeCheck, root, "", err); err != nil {
		t.Fatal(err)
	}
	if len(rec.entries) != 1 || rec.entries[0].FailureReason != FailureReasonIO || len(rec.entries[0].MissingArtifacts) != 0 {
		t.Fatalf("unexpected run evidence: %+v", rec.entries)
	}
}

type unreadableOutput struct {
	memFS
	path string
}

func (f unreadableOutput) ReadFile(path string) ([]byte, error) {
	if path == f.path {
		return nil, &fs.PathError{Op: "read", Path: path, Err: fs.ErrPermission}
	}
	return f.memFS.ReadFile(path)
}
