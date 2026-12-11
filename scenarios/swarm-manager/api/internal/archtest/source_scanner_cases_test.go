package archtest

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestGoSourceReferencesFindsStoredMethodValue(t *testing.T) {
	source := []byte(`package fixture
var start = service.StartWorkflow
`)
	got, err := goSourceReferences(source, "StartWorkflow", "CollectWorkflow")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"service.StartWorkflow"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("references = %v, want %v", got, want)
	}
}

func TestGoSourceReferencesIgnoresCommentsAndStrings(t *testing.T) {
	source := []byte("package fixture\n" +
		"// service.StartWorkflow(\n" +
		"const note = \"service.CollectWorkflow(\"\n")
	got, err := goSourceReferences(source, "StartWorkflow", "CollectWorkflow")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("references = %v, want no source selectors", got)
	}
}

func TestGoSourceReferencesFindsDirectFunctionCalls(t *testing.T) {
	source := []byte("package fixture\nfunc run() { StartWorkflow() }\n")
	got, err := goSourceReferences(source, "StartWorkflow")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"StartWorkflow"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("references = %v, want %v", got, want)
	}
}

func TestWorkflowTransportReferencesKeepsOwnerExclusions(t *testing.T) {
	apiRoot := t.TempDir()
	write := func(rel, source string) {
		t.Helper()
		path := filepath.Join(apiRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/domain.go", "package internal\nvar start = service.StartWorkflow\n")
	write("internal/transitionrunner/runner.go", "package transitionrunner\nvar start = service.StartWorkflow\n")
	write("internal/agentmanager/workflow.go", "package agentmanager\nvar start = service.CollectWorkflow\n")
	write("internal/domain_test.go", "package internal\nvar start = service.CollectWorkflow\n")

	got, err := workflowTransportReferences(apiRoot)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(apiRoot, "internal/domain.go") + ": service.StartWorkflow"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("violations = %v, want %v", got, want)
	}
}
