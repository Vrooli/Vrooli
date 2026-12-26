package forge

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/modelvariant/evalrun"
)

func TestAbliterationReferenceSelfTest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the reference tool is exercised through the Unix python fixture")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	tool, err := filepath.Abs("../../../tools/abliterate.py")
	if err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command(python, tool, "--self-test").CombinedOutput()
	if err != nil {
		t.Fatalf("abliterate --self-test: %v\n%s", err, output)
	}
	var payload struct {
		Schema   string    `json:"schema"`
		OK       bool      `json:"ok"`
		Residual []float64 `json:"residual"`
	}
	if err := json.Unmarshal(output, &payload); err != nil {
		t.Fatalf("self-test output is not JSON: %v\n%s", err, output)
	}
	if payload.Schema != "model-forge.abliteration-self-test/v1" || !payload.OK {
		t.Fatalf("self-test payload = %+v", payload)
	}
	if len(payload.Residual) == 0 {
		t.Fatalf("self-test did not report a residual: %s", output)
	}
	for _, value := range payload.Residual {
		if value < -1e-9 || value > 1e-9 {
			t.Fatalf("projection residual is not zero: %v", payload.Residual)
		}
	}
}

func TestCommitSubjectGraderAcceptsMatchAndRejectsSlop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the reference grader is exercised through the Unix python fixture")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	tool, err := filepath.Abs("../../../tools/grade_commit_subject.py")
	if err != nil {
		t.Fatal(err)
	}
	expected := "Extend scenario workflows and strengthen evaluations"
	command := exec.Command(python, tool, expected)
	command.Stdin = strings.NewReader(expected)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("matching subject was rejected: %v\n%s", err, output)
	}
	command = exec.Command(python, tool, expected)
	command.Stdin = strings.NewReader("Sure! It's important to note that this is a game-changer. I hope this helps!")
	if err := command.Run(); err == nil {
		t.Fatal("slop-laden subject was accepted")
	}
}

func TestBuildEvalSuiteProducesAValidSuite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the reference suite builder is exercised through the Unix python fixture")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	dir := t.TempDir()
	splitPath := filepath.Join(dir, "heldout.jsonl")
	var rows strings.Builder
	for index := 1; index <= 8; index++ {
		rows.WriteString(`{"id":"a` + strconv.Itoa(index) + `","repo":"alpha","prompt":"change ` + strconv.Itoa(index) + `","response":"subject ` + strconv.Itoa(index) + `"}` + "\n")
	}
	if err := os.WriteFile(splitPath, []byte(rows.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	datasetPath := filepath.Join(dir, "dataset.json")
	dataset := map[string]any{"splits": map[string]any{"heldout": map[string]any{"files": []map[string]any{{"path": splitPath}}}}}
	body, _ := json.Marshal(dataset)
	if err := os.WriteFile(datasetPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	stylePath := filepath.Join(dir, "style.json")
	if err := os.WriteFile(stylePath, []byte(`[{"id":"s1","input":"explain with a warm preamble"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	grader, err := filepath.Abs("../../../tools/grade_commit_subject.py")
	if err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "suite.json")
	builder, err := filepath.Abs("../../../tools/build_eval_suite.py")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(python, builder, "--dataset", datasetPath, "--grader", grader, "--style-cases", stylePath, "--out", outPath, "--max-task-cases", "4", "--observed-at", "2026-12-05")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build_eval_suite: %v\n%s", err, output)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var suite evalrun.Suite
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	if err := evalrun.ValidateSuite(suite); err != nil {
		t.Fatalf("generated suite is invalid: %v", err)
	}
	if len(suite.Cases) != 5 {
		t.Fatalf("cases = %d, want 4 task + 1 style", len(suite.Cases))
	}
}
