package archtest

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFreshMaintainerFindsNestedReceiverMethodValue(t *testing.T) {
	apiRoot := t.TempDir()
	path := filepath.Join(apiRoot, "internal", "domain.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	source := `package internal
// s.runner.CollectWorkflow should be ignored
const note = "s.runner.CollectWorkflow"
var dispatch = s.runner.CollectWorkflow
`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := workflowTransportReferences(apiRoot)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{path + ": s.runner.CollectWorkflow"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("violations = %v, want %v", got, want)
	}
}
