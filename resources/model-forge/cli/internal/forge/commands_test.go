package forge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/datasetbuild"
	"github.com/vrooli/vrooli/packages/modelvariant/evalrun"
	"github.com/vrooli/vrooli/packages/modelvariant/ingest"
	"github.com/vrooli/vrooli/packages/modelvariant/serving"
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/admission/admissiontest"
)

func TestRecipeCatalogIsValid(t *testing.T) {
	cat, err := loadCatalog("")
	if err != nil {
		t.Fatalf("loadCatalog: %v", err)
	}
	if len(cat.Recipes) != 11 {
		t.Fatalf("recipe count = %d, want 11", len(cat.Recipes))
	}
	for _, id := range []string{"quantize-gguf", "lora-sft", "qlora-sft", "abliterate-noslop", "abliterate-terse", "abliterate-default", "merge-lora", "export-gguf", "distill-compact", "wav2vec2-ctc-lora"} {
		if _, err := cat.Resolve(id); err != nil {
			t.Fatalf("missing recipe %q: %v", id, err)
		}
	}
}

func TestDatasetFilePinsManifestPreservesLargePlanWithoutArgExpansion(t *testing.T) {
	files := make([]modelvariant.FilePin, 12001)
	files[0] = modelvariant.FilePin{Path: "/dataset/train.jsonl", SHA256: strings.Repeat("a", 64), Bytes: 4096}
	for i := 1; i < len(files); i++ {
		files[i] = modelvariant.FilePin{
			Path:   fmt.Sprintf("/dataset/audio/speaker-%02d-condition-%02d-utterance-%04d.wav", i%20, i%8, i),
			SHA256: strings.Repeat("b", 64), Bytes: 64044,
		}
	}
	plan := modelvariant.Plan{
		PlanSHA256: strings.Repeat("c", 64),
		Dataset: &modelvariant.DatasetPin{
			ID: "drvctk-training", Revision: "sha256-test", ManifestSHA256: strings.Repeat("d", 64),
			Split: "train", Files: files,
		},
	}
	got, err := datasetFilePinsManifestForPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != "model-forge.dataset-file-pins/v1" || got.PlanSHA256 != plan.PlanSHA256 || len(got.Files) != len(files) {
		t.Fatalf("runtime dataset pin projection lost plan identity or file pins: %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) < 1_000_000 {
		t.Fatalf("large audio dataset pins were unexpectedly dropped: %d bytes", len(encoded))
	}
}

func TestRecipesAndEnginesCommands(t *testing.T) {
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	if err := runRecipesValidate(deps, nil); err != nil {
		t.Fatalf("recipes validate: %v", err)
	}
	if !strings.Contains(out.String(), "11 recipes") {
		t.Fatalf("unexpected validate output: %s", out.String())
	}
	out.Reset()
	if err := runEnginesList(deps, []string{"--json"}); err != nil {
		t.Fatalf("engines list: %v", err)
	}
	if !strings.Contains(out.String(), "peft-sft") || !strings.Contains(out.String(), "heretic") || !strings.Contains(out.String(), "audio-ctc-lora") {
		t.Fatalf("engines list missing engines: %s", out.String())
	}
}

func TestDatasetAndPlanLifecycleCommands(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, testPlanInput(t, dir))

	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }

	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v\nstderr: %s", err, errOut.String())
	}
	if _, err := os.Stat(planPath); err != nil {
		t.Fatalf("plan was not written: %v", err)
	}
	out.Reset()
	if err := runPlansValidate(deps, []string{"--file", planPath, "--json"}); err != nil {
		t.Fatalf("plans validate: %v", err)
	}
	if !strings.Contains(out.String(), `"status": "pass"`) {
		t.Fatalf("unexpected validate output: %s", out.String())
	}
	out.Reset()
	if err := runPlansExplain(deps, []string{"--file", planPath, "--json"}); err != nil {
		t.Fatalf("plans explain: %v", err)
	}
	if !strings.Contains(out.String(), `"ready": false`) {
		t.Fatalf("expected missing toolchains in explain: %s", out.String())
	}

	out.Reset()
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatalf("jobs create: %v\nstderr: %s", err, errOut.String())
	}
	jobID := testPlanJobID
	if err := runJobsGet(deps, []string{jobID}); err != nil {
		t.Fatalf("jobs get: %v", err)
	}
	for _, transition := range [][2]string{{"admitted", "capacity granted"}, {"running", "engine started"}, {"exported", "artifact exported"}} {
		if err := runJobsTransition(deps, []string{"--id", jobID, "--to", transition[0], "--reason", transition[1]}); err != nil {
			t.Fatalf("transition to %s: %v", transition[0], err)
		}
	}
	resultPath := filepath.Join(dir, "evaluation.json")
	writeTestJSON(t, resultPath, testEvaluation(planPath))
	out.Reset()
	if err := runJobsEvaluate(deps, []string{"--id", jobID, "--result", resultPath, "--promote", "--json"}); err != nil {
		t.Fatalf("jobs evaluate: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"pass": true`) {
		t.Fatalf("expected a passing gate: %s", out.String())
	}
	if err := runJobsReport(deps, []string{"--id", jobID}); err != nil {
		t.Fatalf("jobs report: %v", err)
	}
	if !strings.Contains(out.String(), "Held-out evaluation") {
		t.Fatalf("report missing evaluation: %s", out.String())
	}
}

func TestJobsRunExecutesAdmittedPlan(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, testPlanInput(t, dir))
	trainer := filepath.Join(dir, "fake-trainer")
	script := `#!/usr/bin/env bash
set -euo pipefail
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$out"
printf 'adapter weights' > "$out/adapter_model.safetensors"
printf '{}' > "$out/adapter_config.json"
`
	if err := os.WriteFile(trainer, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", trainer)

	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v\nstderr: %s", err, errOut.String())
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatalf("jobs create: %v", err)
	}
	out.Reset()
	if err := runJobsAdmitCheck(deps, []string{"--id", testPlanJobID, "--json"}); err != nil {
		t.Fatalf("admit-check: %v", err)
	}
	var report struct {
		Asks     string         `json:"asks"`
		VRAM     int64          `json:"vram_bytes"`
		RAMBytes int64          `json:"ram_bytes"`
		Decision map[string]any `json:"decision"`
		Notes    []string       `json:"notes"`
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("admit-check output: %v\n%s", err, out.String())
	}
	if report.VRAM != 12<<30 || report.RAMBytes != 8<<30 || !strings.Contains(report.Asks, "vram 12.0 GiB") {
		t.Fatalf("admit-check does not say what the plan asks for: %s", out.String())
	}
	if report.Decision != nil || len(report.Notes) == 0 {
		t.Fatalf("admit-check decided without a run time: %s", out.String())
	}
	if err := runJobsTransition(deps, []string{"--id", testPlanJobID, "--to", "admitted", "--reason", "test admission"}); err != nil {
		t.Fatalf("admit: %v", err)
	}
	out.Reset()
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--verify-digests", "--json"}); err != nil {
		t.Fatalf("jobs run: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "adapter_model.safetensors") {
		t.Fatalf("unexpected run output: %s", out.String())
	}
	record, err := openStore(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := record.Get(context.Background(), testPlanJobID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != modelvariant.StateExported || got.Result == nil || got.Result.Artifact == nil {
		t.Fatalf("job did not export an artifact: %+v", got)
	}
	if len(got.Progress) < 3 {
		t.Fatalf("jobs run recorded too little progress: %+v", got.Progress)
	}
	for _, event := range got.Progress {
		if err := modelvariant.ValidateProgressEvent(event); err != nil {
			t.Fatalf("invalid progress event: %v", err)
		}
	}
	if len(got.Result.Artifact.Files) != 2 {
		t.Fatalf("artifact files = %d, want 2", len(got.Result.Artifact.Files))
	}
	evalPath := filepath.Join(dir, "evaluation.json")
	evaluation := testEvaluation(planPath)
	for _, file := range got.Result.Artifact.Files {
		if filepath.Base(file.Path) == "adapter_model.safetensors" {
			evaluation.CandidateDigest = file.SHA256
		}
	}
	writeTestJSON(t, evalPath, evaluation)
	if err := runJobsEvaluate(deps, []string{"--id", testPlanJobID, "--result", evalPath, "--promote"}); err != nil {
		t.Fatalf("jobs evaluate after run: %v", err)
	}
	out.Reset()
	if err := runJobsReport(deps, []string{"--id", testPlanJobID}); err != nil {
		t.Fatalf("jobs report after run: %v", err)
	}
	if !strings.Contains(out.String(), "Held-out evaluation") {
		t.Fatalf("model card lost the evaluation after run: %s", out.String())
	}
	out.Reset()
	if err := runVariantsPromote(deps, []string{"--job", testPlanJobID, "--json"}); err != nil {
		t.Fatalf("variants promote: %v", err)
	}
	if !strings.Contains(out.String(), `"role": "code.local"`) {
		t.Fatalf("unexpected promotion output: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "catalog", "serving", "code.local.json")); err != nil {
		t.Fatalf("serving projection missing: %v", err)
	}
	out.Reset()
	if err := runVariantsPromote(deps, []string{"--job", testPlanJobID, "--json"}); err != nil {
		t.Fatalf("re-promoting the same job should be idempotent: %v", err)
	}
	out.Reset()
	if err := runVariantsCurrent(deps, []string{"--role", "code.local", "--json"}); err != nil {
		t.Fatalf("variants current: %v", err)
	}
	if !strings.Contains(out.String(), `"id": "job-lora-1"`) {
		t.Fatalf("unexpected current variant: %s", out.String())
	}
}

func TestDatasetValidateCommand(t *testing.T) {
	dir := t.TempDir()
	manifest := testDatasetManifest(t, dir)
	path := filepath.Join(dir, "dataset.json")
	writeTestJSON(t, path, manifest)
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	if err := runDatasetValidate(deps, []string{"--file", path, "--json"}); err != nil {
		t.Fatalf("dataset validate: %v", err)
	}
	if !strings.Contains(out.String(), `"status": "pass"`) {
		t.Fatalf("unexpected output: %s", out.String())
	}
	out.Reset()
	if err := runDatasetPin(deps, []string{"--file", path, "--split", "train", "--json"}); err != nil {
		t.Fatalf("dataset pin: %v", err)
	}
	if !strings.Contains(out.String(), `"split": "train"`) {
		t.Fatalf("unexpected pin: %s", out.String())
	}
}

func TestDatasetIngestBuildCommand(t *testing.T) {
	dir := t.TempDir()
	docs := filepath.Join(dir, "docs")
	for _, name := range []string{"a", "b"} {
		if err := os.MkdirAll(filepath.Join(docs, name), 0o700); err != nil {
			t.Fatal(err)
		}
		body := "# " + name + "\n\nOperator-owned documentation for " + name + ".\n"
		if err := os.WriteFile(filepath.Join(docs, name, name+".md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	specPath := filepath.Join(dir, "ingest-spec.json")
	outDir := filepath.Join(dir, "ingest")
	writeTestJSON(t, specPath, ingest.Spec{
		Schema: ingest.SpecSchema, ID: "docs-ingest", Revision: strings.Repeat("a", 40),
		Source: "operator documentation", License: "Apache-2.0", Rights: testRights(t, dir, "ingest-rights.json"),
		OutputDir:  outDir,
		Sources:    []ingest.Source{{Kind: "text", Path: docs, Extensions: []string{".md"}}},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "docs", Confidence: "high", ObservedAt: "2026-12-04"},
		Build: &ingest.BuildRequest{
			Split: map[string]float64{"train": 0.5, "heldout": 0.5}, LicenseReviewed: true, Reviewer: "operator",
		},
	})
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := runDatasetIngest(deps, []string{"--spec", specPath, "--build", "--json"}); err != nil {
		t.Fatalf("datasets ingest: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"rows": 2`) {
		t.Fatalf("unexpected ingest output: %s", out.String())
	}
	manifest, err := loadDataset(filepath.Join(outDir, "dataset", "dataset.json"))
	if err != nil {
		t.Fatalf("load built dataset: %v", err)
	}
	if len(manifest.Splits) != 2 {
		t.Fatalf("split count = %d, want 2", len(manifest.Splits))
	}
	if _, err := os.Stat(filepath.Join(outDir, "dataset-spec.json")); err != nil {
		t.Fatalf("dataset spec not retained: %v", err)
	}
}

func TestDatasetBuildAndScanCommands(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rows := `{"id":"a1","repo":"alpha","task_family":"fix","text":"alpha one"}` + "\n" +
		`{"id":"b1","repo":"beta","task_family":"add","text":"beta one"}` + "\n" +
		`{"id":"c1","repo":"gamma","task_family":"docs","text":"gamma one"}` + "\n"
	if err := os.WriteFile(filepath.Join(sourceDir, "rows.jsonl"), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(dir, "spec.json")
	outDir := filepath.Join(dir, "dataset")
	writeTestJSON(t, specPath, datasetbuild.Spec{
		Schema: datasetbuild.SpecSchema, ID: "built-dataset", Revision: strings.Repeat("a", 40),
		Source: "operator traces", License: "Apache-2.0", Rights: testRights(t, dir, "build-rights.json"),
		OutputDir:  outDir,
		Sources:    []datasetbuild.Source{{Path: sourceDir, Include: []string{"*.jsonl"}, Format: "jsonl", GroupFields: []string{"repo", "task_family"}}},
		Split:      datasetbuild.SplitSpec{Ratios: map[string]float64{"train": 0.34, "dev": 0.33, "heldout": 0.33}, Salt: "test"},
		Scrub:      datasetbuild.ScrubSpec{Mode: "reject", LicenseReviewed: true, Reviewer: "operator"},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	})
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := runDatasetBuild(deps, []string{"--spec", specPath, "--json"}); err != nil {
		t.Fatalf("datasets build: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"rows_written": 3`) {
		t.Fatalf("unexpected build output: %s", out.String())
	}
	manifest, err := loadDataset(filepath.Join(outDir, "dataset.json"))
	if err != nil {
		t.Fatalf("load built dataset: %v", err)
	}
	if len(manifest.Splits) != 3 {
		t.Fatalf("split count = %d, want 3", len(manifest.Splits))
	}

	scanPath := filepath.Join(dir, "scan.jsonl")
	if err := os.WriteFile(scanPath, []byte(`{"id":"x","repo":"a","text":"email alice@example.com"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runDatasetScan(deps, []string{"--json", scanPath}); err != nil {
		t.Fatalf("datasets scan: %v", err)
	}
	if !strings.Contains(out.String(), `"email": 1`) {
		t.Fatalf("scan did not count the email: %s", out.String())
	}
}

func TestEvaluationCommandsEndToEnd(t *testing.T) {
	dir := t.TempDir()
	suite := evalrun.Suite{
		Schema: evalrun.SuiteSchema, ID: "demo-heldout", Revision: strings.Repeat("8", 40), Split: "heldout",
		GraderRevision: strings.Repeat("9", 40), PrimaryMetric: "pass_rate",
		Generation: evalrun.Generation{MaxTokens: 16},
		Cases: []evalrun.Case{
			{ID: "one", Input: "one", Grader: evalrun.GraderSpec{Kind: "exact", Value: "right"}},
			{ID: "two", Input: "two", Grader: evalrun.GraderSpec{Kind: "exact", Value: "right"}},
		},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	digest, err := evalrun.CaseManifestDigest(suite)
	if err != nil {
		t.Fatal(err)
	}
	suitePath := filepath.Join(dir, "suite.json")
	writeTestJSON(t, suitePath, suite)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		content := "wrong"
		if request.Model == "candidate" {
			content = "right"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}},
		})
	}))
	defer server.Close()

	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := runEvaluationSuite(deps, []string{"validate", "--file", suitePath, "--json"}); err != nil {
		t.Fatalf("suite validate: %v", err)
	}
	if !strings.Contains(out.String(), digest) {
		t.Fatalf("suite digest missing: %s", out.String())
	}

	input := testPlanInput(t, dir)
	input.Evaluation = modelvariant.EvaluationPin{
		SuiteID: suite.ID, SuiteRevision: suite.Revision, CaseManifestSHA: digest,
		Split: "heldout", GraderRevision: suite.GraderRevision, PrimaryMetric: "pass_rate", MinDelta: 0.5,
		Guardrails: map[string]float64{"refusal_rate": 0.01},
	}
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, input)
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v", err)
	}
	plan, err := readPlan(planPath)
	if err != nil {
		t.Fatal(err)
	}
	resultPath := filepath.Join(dir, "evaluation.json")
	out.Reset()
	if err := runEvaluationRun(deps, []string{
		"--suite", suitePath, "--job", plan.JobID,
		"--base-url", server.URL, "--base-model", "base",
		"--candidate-url", server.URL, "--candidate-model", "candidate",
		"--base-digest", plan.PrimaryInputSHA(),
		"--candidate-digest", strings.Repeat("c", 64),
		"--out", resultPath, "--json",
	}); err != nil {
		t.Fatalf("evaluation run: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"pass_rate": 1`) {
		t.Fatalf("unexpected evaluation output: %s", out.String())
	}
	out.Reset()
	if err := runEvaluationGate(deps, []string{"--plan", planPath, "--result", resultPath, "--json"}); err != nil {
		t.Fatalf("evaluation gate: %v", err)
	}
	if !strings.Contains(out.String(), `"pass": true`) {
		t.Fatalf("gate did not pass: %s", out.String())
	}
}

func TestVariantsRollbackCommand(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	catalog, err := openCatalog(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Promote(testCatalogVariant(t, dir, "variant-1", "code.local")); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Promote(testCatalogVariant(t, dir, "variant-2", "code.local")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runVariantsRollback(deps, []string{"--role", "code.local", "--reason", "test regression"}); err != nil {
		t.Fatalf("variants rollback: %v", err)
	}
	current, ok, err := catalog.Current("code.local")
	if err != nil || !ok || current.ID != "variant-1" {
		t.Fatalf("rollback current = %+v, %t, %v", current, ok, err)
	}
	if _, err := os.Stat(filepath.Join(root, "catalog", "serving", "code.local.json")); err != nil {
		t.Fatalf("serving projection missing after rollback: %v", err)
	}
}

func testCatalogVariant(t *testing.T, dir, id, role string) variantcatalog.Variant {
	t.Helper()
	rights := testRights(t, dir, "variant-rights-"+id+".json")
	return variantcatalog.Variant{
		ID: id, JobID: "job-" + id, PlanSHA256: strings.Repeat("a", 64),
		ExperimentID: "exp-1", ArmID: id, Role: role, Recipe: "lora-sft",
		Artifact: modelvariant.ArtifactPin{
			ModelID: "model-" + id, Source: "model-forge://exp-1/" + id, Revision: strings.Repeat("b", 64),
			Format: "safetensors",
			Files:  []modelvariant.FilePin{{Path: filepath.Join(dir, id+".safetensors"), SHA256: strings.Repeat("c", 64), Bytes: 1024}},
			Rights: rights,
		},
		Evaluation: modelvariant.EvaluationResult{
			Schema: modelvariant.EvaluationSchema, JobID: "job-" + id, SuiteID: "suite", SuiteRevision: strings.Repeat("d", 40),
			CaseManifestSHA: strings.Repeat("e", 64), Split: "heldout", GraderRevision: strings.Repeat("f", 40),
			BaseDigest: strings.Repeat("1", 64), CandidateDigest: strings.Repeat("2", 64),
			BaseMetrics: map[string]float64{"pass_rate": 0.5}, CandidateMetrics: map[string]float64{"pass_rate": 0.8},
			Decision: "pass", RecordedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		},
		RuntimeTargets: []modelvariant.RuntimePin{{Name: "ollama", Format: "safetensors", Serving: true}},
	}
}

func TestEvaluationSuiteFromDatasetCommand(t *testing.T) {
	dir := t.TempDir()
	splitPath := filepath.Join(dir, "heldout.jsonl")
	rows := `{"id":"one","prompt":"What failed?","response":"The fixture was stale."}` + "\n" +
		`{"id":"two","prompt":"Add health.","response":"Added /healthz."}` + "\n"
	if err := os.WriteFile(splitPath, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(rows))
	manifest := modelvariant.DatasetManifest{
		Schema: modelvariant.DatasetSchema, ID: "heldout-demo", Revision: strings.Repeat("a", 40),
		CreatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		Source:    "operator traces", License: "Apache-2.0", Rights: testRights(t, dir, "evalgen-rights.json"),
		Splits: map[string]modelvariant.Split{
			"heldout": {Files: []modelvariant.FilePin{{Path: splitPath, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(rows))}}, Purpose: "qualification"},
		},
		Scrub:      modelvariant.ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "operator"},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	datasetPath := filepath.Join(dir, "dataset.json")
	writeTestJSON(t, datasetPath, manifest)
	suitePath := filepath.Join(dir, "suite.json")
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := runEvaluationSuiteFromDataset(deps, []string{"--dataset", datasetPath, "--split", "heldout", "--id", "heldout-suite", "--out", suitePath, "--json"}); err != nil {
		t.Fatalf("suite from-dataset: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"cases": 2`) {
		t.Fatalf("unexpected generation output: %s", out.String())
	}
	suite, err := readSuite(suitePath)
	if err != nil {
		t.Fatalf("generated suite is invalid: %v", err)
	}
	if suite.ID != "heldout-suite" || len(suite.Cases) != 2 {
		t.Fatalf("suite = %+v", suite)
	}
	if suite.Cases[0].Grader.Kind != "contains" || suite.Cases[0].Expected == "" {
		t.Fatalf("case grader = %+v", suite.Cases[0].Grader)
	}
}

func TestEvaluationGradersAndRewriteV2Suite(t *testing.T) {
	dir := t.TempDir()
	rows := `{"id":"one","text":"Open Export on a piece. Briefs stay private."}` + "\n"
	splitPath := filepath.Join(dir, "heldout.jsonl")
	if err := os.WriteFile(splitPath, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(rows))
	manifest := modelvariant.DatasetManifest{
		Schema: modelvariant.DatasetSchema, ID: "rewrite-demo", Revision: strings.Repeat("b", 40),
		CreatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		Source:    "operator traces", License: "Apache-2.0", Rights: testRights(t, dir, "rewrite-rights.json"),
		Splits: map[string]modelvariant.Split{
			"heldout": {Files: []modelvariant.FilePin{{Path: splitPath, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(rows))}}, Purpose: "qualification"},
		},
		Scrub:      modelvariant.ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "operator"},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	datasetPath := filepath.Join(dir, "dataset.json")
	writeTestJSON(t, datasetPath, manifest)
	suitePath := filepath.Join(dir, "suite.json")
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := runEvaluationGraders(deps, []string{"--json"}); err != nil {
		t.Fatalf("evaluation graders: %v", err)
	}
	if !strings.Contains(out.String(), `"rewrite_v2"`) {
		t.Fatalf("grader registry missing rewrite_v2: %s", out.String())
	}
	out.Reset()
	if err := runEvaluationSuiteFromDataset(deps, []string{"--dataset", datasetPath, "--split", "heldout", "--id", "rewrite-suite", "--input-field", "text", "--grader", "rewrite_v2", "--out", suitePath, "--json"}); err != nil {
		t.Fatalf("rewrite_v2 suite from-dataset: %v\nstderr: %s", err, errOut.String())
	}
	suite, err := readSuite(suitePath)
	if err != nil {
		t.Fatalf("generated rewrite suite is invalid: %v", err)
	}
	if len(suite.Cases) != 1 || suite.Cases[0].Grader.Kind != "rewrite_v2" || suite.Cases[0].Grader.Value != "" || suite.Cases[0].Expected != "" {
		t.Fatalf("rewrite suite = %+v", suite)
	}
}

func TestJobsRunAutoAdmits(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, testPlanInput(t, dir))
	trainer := filepath.Join(dir, "fake-trainer")
	script := `#!/usr/bin/env bash
set -euo pipefail
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$out"
printf 'adapter weights' > "$out/adapter_model.safetensors"
printf '{}' > "$out/adapter_config.json"
`
	if err := os.WriteFile(trainer, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", trainer)

	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	host := admissiontest.NewHost(t, 0)
	deps.Admission = host.Broker
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v", err)
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatalf("jobs create: %v", err)
	}
	out.Reset()
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--admit", "--json"}); err != nil {
		t.Fatalf("jobs run --admit: %v\nstderr: %s", err, errOut.String())
	}
	store, err := openStore(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.Get(context.Background(), testPlanJobID)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != modelvariant.StateExported {
		t.Fatalf("state = %s, want exported", record.State)
	}
	admissionPath := filepath.Join(root, "artifacts", testPlanJobID, "admission-receipt.json")
	if _, err := os.Stat(admissionPath); err != nil {
		t.Fatalf("admission receipt missing: %v", err)
	}
	runReceiptPath := filepath.Join(root, "artifacts", testPlanJobID, "run-receipt.json")
	body, err := os.ReadFile(runReceiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"claims"`) || !strings.Contains(string(body), `"status": "completed"`) {
		t.Fatalf("run receipt missing admission evidence: %s", body)
	}
	if live := host.Live("model-forge:" + testPlanJobID); len(live) != 0 {
		t.Fatalf("claims still held after the run settled: %+v", live)
	}
}

func TestVariantsServePlanApplyRollback(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	policyPath := filepath.Join(dir, "model-policy.json")
	original := []byte(`{"schema_version":1,"roles":{"code.local":{"model":"old"}},"models":{"old":{"bytes":1}}}` + "\n")
	if err := os.WriteFile(policyPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.gguf")
	artifactBody := []byte("GGUF-serving-bytes")
	if err := os.WriteFile(artifactPath, artifactBody, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(artifactBody)
	variant := testCatalogVariant(t, dir, "variant-gguf", "code.local")
	variant.Artifact.Format = "gguf"
	variant.Artifact.Files = []modelvariant.FilePin{{Path: artifactPath, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(artifactBody))}}
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	catalog, err := openCatalog(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Promote(variant); err != nil {
		t.Fatal(err)
	}
	planDir := filepath.Join(dir, "serve")
	out.Reset()
	if err := runVariantsServePlan(deps, []string{"--role", "code.local", "--policy", policyPath, "--out", planDir, "--json"}); err != nil {
		t.Fatalf("serve-plan: %v\nstderr: %s", err, errOut.String())
	}
	planPath := filepath.Join(planDir, "serving-plan.json")
	var plan serving.Plan
	body, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Target != "llama-cpp" || plan.Role != "code.local" || plan.ModelID == "" {
		t.Fatalf("plan = %+v", plan)
	}
	if err := runVariantsServeApply(deps, []string{"--plan", planPath, "--json"}); err != nil {
		t.Fatalf("serve-apply: %v", err)
	}
	applied, _ := os.ReadFile(policyPath)
	if string(applied) == string(original) {
		t.Fatal("serve-apply did not change the policy")
	}
	if _, err := os.Stat(filepath.Join(planDir, "apply-receipt.json")); err != nil {
		t.Fatalf("apply receipt missing: %v", err)
	}
	if err := runVariantsServeRollback(deps, []string{"--plan", planPath, "--json"}); err != nil {
		t.Fatalf("serve-rollback: %v", err)
	}
	restored, _ := os.ReadFile(policyPath)
	if string(restored) != string(original) {
		t.Fatalf("serve-rollback did not restore the policy:\n%s", restored)
	}
	if _, err := os.Stat(filepath.Join(planDir, "rollback-receipt.json")); err != nil {
		t.Fatalf("rollback receipt missing: %v", err)
	}
}

type forgeOllamaInventory struct {
	models map[string]serving.OllamaModel
}

func (f forgeOllamaInventory) LookupModel(_ context.Context, name string) (serving.OllamaModel, error) {
	if model, ok := f.models[name]; ok {
		return model, nil
	}
	return serving.OllamaModel{}, errors.New("tag not installed")
}

func TestVariantsServePlanOllama(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	policyPath := filepath.Join(dir, "ollama-policy.json")
	original := []byte(`{
  "schema_version": "fixture",
  "roles": {"code.local": {"model": "base:latest", "required_capabilities": ["generate"], "preference": 20, "provenance": {"source_kind": "manual_policy", "confidence": "high", "source": "fixture", "observed_at": "2026-12-04"}}},
  "models": {"base:latest": {"family": "qwen", "capabilities": ["generate"], "modalities": {"input": ["text"], "output": ["text"]}, "disk_size_gb_estimate": 2, "ram_gb_estimate": 4, "vram_gb_estimate": 4, "provenance": {"identity": {"source_kind": "manual_policy", "confidence": "high", "source": "fixture", "observed_at": "2026-12-04"}}, "rights": {"artifact_id": "ollama/base", "revision": "v1", "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "license_id": "Apache-2.0", "classification": "unrestricted"}}},
  "constraints": {"provenance_source_kinds": ["manual_policy"], "modality_vocabulary": ["text"], "role_preference_order": ["code.local"]},
  "retention": {"pinned": [], "cold_after": "24h", "rationale": "fixture"},
  "residency": {"resident_roles": [], "idle_unload_seconds": 600, "rationale": "fixture"}
}
`)
	if err := os.WriteFile(policyPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	artifactBody := []byte("adapter")
	if err := os.WriteFile(artifactPath, artifactBody, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(artifactBody)
	variant := testCatalogVariant(t, dir, "variant-ollama", "code.local")
	variant.Artifact.Files = []modelvariant.FilePin{{Path: artifactPath, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(artifactBody))}}
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	deps.OllamaInventory = forgeOllamaInventory{models: map[string]serving.OllamaModel{
		"model-forge/variant-ollama": {Name: "model-forge/variant-ollama", Digest: strings.Repeat("9", 64), Size: 1024},
	}}
	catalog, err := openCatalog(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Promote(variant); err != nil {
		t.Fatal(err)
	}
	planDir := filepath.Join(dir, "serve-ollama")
	out.Reset()
	if err := runVariantsServePlan(deps, []string{"--role", "code.local", "--target", "ollama", "--policy", policyPath, "--out", planDir, "--observed-at", "2026-12-04", "--json"}); err != nil {
		t.Fatalf("serve-plan ollama: %v\nstderr: %s", err, errOut.String())
	}
	planPath := filepath.Join(planDir, "serving-plan.json")
	var plan serving.Plan
	body, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Target != serving.TargetOllama || plan.ModelID != "model-forge/variant-ollama" || plan.ModelDigest != strings.Repeat("9", 64) {
		t.Fatalf("plan = %+v", plan)
	}
	if err := runVariantsServeApply(deps, []string{"--plan", planPath, "--json"}); err != nil {
		t.Fatalf("serve-apply: %v", err)
	}
	if err := runVariantsServeRollback(deps, []string{"--plan", planPath, "--json"}); err != nil {
		t.Fatalf("serve-rollback: %v", err)
	}
	restored, _ := os.ReadFile(policyPath)
	if string(restored) != string(original) {
		t.Fatal("serve-rollback did not restore the Ollama policy")
	}
}

func TestVariantsServePlanAIGateway(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	gatewayPath := filepath.Join(dir, "inference-role-catalog.json")
	original := []byte(`{"schema_version":1,"roles":{"chat.default":{"description":"fixture","candidates":[{"provider":"ollama","resource_role":"chat.default","reason":"primary"}]}}}`)
	if err := os.WriteFile(gatewayPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	resourcePolicyPath := filepath.Join(dir, "provider-policy.json")
	if err := os.WriteFile(resourcePolicyPath, []byte(`{"roles":{"code.local":{"model":"model-forge/variant-gateway"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	artifactBody := []byte("adapter")
	if err := os.WriteFile(artifactPath, artifactBody, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(artifactBody)
	variant := testCatalogVariant(t, dir, "variant-gateway", "code.local")
	variant.Artifact.Files = []modelvariant.FilePin{{Path: artifactPath, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(artifactBody))}}
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	catalog, err := openCatalog(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Promote(variant); err != nil {
		t.Fatal(err)
	}
	planDir := filepath.Join(dir, "serve-gateway")
	out.Reset()
	if err := runVariantsServePlan(deps, []string{
		"--role", "code.local", "--target", "ai-gateway", "--policy", gatewayPath,
		"--gateway-role", "chat.default", "--resource-role", "code.local",
		"--resource-policy", resourcePolicyPath, "--out", planDir, "--json",
	}); err != nil {
		t.Fatalf("serve-plan gateway: %v\nstderr: %s", err, errOut.String())
	}
	planPath := filepath.Join(planDir, "serving-plan.json")
	var plan serving.Plan
	body, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Target != serving.TargetAIGateway || plan.Role != "chat.default" || plan.ResourceModel != "model-forge/variant-gateway" {
		t.Fatalf("plan = %+v", plan)
	}
	if err := runVariantsServeApply(deps, []string{"--plan", planPath, "--json"}); err != nil {
		t.Fatalf("serve-apply: %v", err)
	}
	applied, _ := os.ReadFile(gatewayPath)
	if string(applied) == string(original) {
		t.Fatal("gateway candidate was not applied")
	}
	if err := runVariantsServeRollback(deps, []string{"--plan", planPath, "--json"}); err != nil {
		t.Fatalf("serve-rollback: %v", err)
	}
	restored, _ := os.ReadFile(gatewayPath)
	if string(restored) != string(original) {
		t.Fatal("gateway catalog was not restored")
	}
}

func TestImageLoRARecipePlansAdapter(t *testing.T) {
	dir := t.TempDir()
	inputPath := filepath.Join(dir, "image-plan-input.json")
	planPath := filepath.Join(dir, "image-plan.json")
	input := testPlanInput(t, dir)
	input.RecipeID = "image-lora-sft"
	input.Role = "image.character"
	input.Output = modelvariant.ArtifactTarget{
		Path: filepath.Join(dir, "out", "character.safetensors"), Format: "safetensors", Kind: "adapter",
	}
	writeTestJSON(t, inputPath, input)
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath, "--skip-file-verification"}); err != nil {
		t.Fatalf("plans create: %v\nstderr: %s", err, errOut.String())
	}
	plan, err := readPlan(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Recipe.ID != "image-lora-sft" || plan.Recipe.Kind != modelvariant.KindImageLoRASFT {
		t.Fatalf("recipe = %+v", plan.Recipe)
	}
	if plan.Output.Kind != "adapter" || plan.Output.Format != "safetensors" {
		t.Fatalf("output = %+v", plan.Output)
	}
	if len(plan.Steps) != 1 || plan.Steps[0].Tool != "image-lora-trainer" || plan.Steps[0].Engine != "diffusers-lora" || plan.Steps[0].OutputKind != "adapter" {
		t.Fatalf("steps = %+v", plan.Steps)
	}
	if len(plan.RuntimeTargets) != 1 || plan.RuntimeTargets[0].Name != "image-tools" {
		t.Fatalf("runtime targets = %+v", plan.RuntimeTargets)
	}
}

func TestVariantsAdapterManifest(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	artifactPath := filepath.Join(dir, "image-adapter.safetensors")
	body := []byte("image adapter weights")
	if err := os.WriteFile(artifactPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	variant := testCatalogVariant(t, dir, "variant-image", "image.character")
	variant.RuntimeTargets = []modelvariant.RuntimePin{{Name: "image-tools", Format: "safetensors", Serving: true}}
	variant.Artifact.Format = "safetensors"
	variant.Artifact.Files = []modelvariant.FilePin{{Path: artifactPath, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}}
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	catalog, err := openCatalog(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Promote(variant); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "handoff")
	if err := runVariantsAdapterManifest(deps, []string{"--role", "image.character", "--architecture", "sd15", "--id", "character-lora", "--out", outDir, "--json"}); err != nil {
		t.Fatalf("adapter-manifest: %v\nstderr: %s", err, errOut.String())
	}
	var response struct {
		Handoff serving.ImageAdapterHandoff `json:"handoff"`
		Path    string                      `json:"path"`
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("decode handoff: %v\n%s", err, out.String())
	}
	if response.Handoff.Adapter.ID != "character-lora" || response.Handoff.Adapter.Architecture != "sd15" {
		t.Fatalf("handoff = %+v", response.Handoff.Adapter)
	}
	if !strings.Contains(strings.Join(response.Handoff.Import.Command, " "), "adapters import") {
		t.Fatalf("command = %+v", response.Handoff.Import.Command)
	}
	if _, err := os.Stat(response.Path); err != nil {
		t.Fatalf("handoff file: %v", err)
	}
}

func TestDoctorAndHealth(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return dir
		}
		return ""
	}, &out, &errOut)
	if err := runDoctor(deps, []string{"--json"}); err != nil {
		t.Fatalf("doctor: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"status": "pass"`) {
		t.Fatalf("unexpected doctor output: %s", out.String())
	}
	out.Reset()
	if err := runHealth(deps, []string{}); err != nil {
		t.Fatalf("health: %v", err)
	}
	if !strings.Contains(out.String(), "model-forge pass") {
		t.Fatalf("unexpected health output: %s", out.String())
	}
}

func TestEvaluationGateCommand(t *testing.T) {
	dir := t.TempDir()
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, testPlanInput(t, dir))
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v", err)
	}
	resultPath := filepath.Join(dir, "evaluation.json")
	writeTestJSON(t, resultPath, testEvaluation(planPath))
	out.Reset()
	if err := runEvaluationGate(deps, []string{"--plan", planPath, "--result", resultPath, "--json"}); err != nil {
		t.Fatalf("evaluation gate: %v", err)
	}
	if !strings.Contains(out.String(), `"pass": true`) {
		t.Fatalf("unexpected gate output: %s", out.String())
	}
}

const testPlanJobID = "job-lora-1"

func testPlanInput(t *testing.T, dir string) planInput {
	t.Helper()
	base := modelvariant.ArtifactPin{
		ModelID: "Qwen/Qwen3-4B-Instruct", Source: "https://huggingface.co/Qwen/Qwen3-4B-Instruct",
		Revision: strings.Repeat("a", 40), Format: "safetensors",
		Files:  []modelvariant.FilePin{testPin(t, dir, "model.safetensors", "base weights")},
		Rights: testRights(t, dir, "base-rights.json"),
	}
	dataset := testDatasetManifest(t, dir)
	output := filepath.Join(dir, "out", "candidate.safetensors")
	_ = os.MkdirAll(filepath.Dir(output), 0o700)
	_ = os.MkdirAll(filepath.Join(dir, "work"), 0o700)
	return planInput{
		JobID: testPlanJobID, ExperimentID: "exp-workflow-1", ArmID: "arm-lora", Role: "code.local",
		RecipeID: "lora-sft", Base: base, Dataset: &dataset, DatasetSplit: "train",
		Evaluation: modelvariant.EvaluationPin{
			SuiteID: "coding-heldout", SuiteRevision: strings.Repeat("d", 40), CaseManifestSHA: strings.Repeat("e", 64),
			Split: "heldout", GraderRevision: strings.Repeat("f", 40), PrimaryMetric: "pass_rate", MinDelta: 0.02,
			Guardrails: map[string]float64{"refusal_rate": 0.01},
		},
		Output: modelvariant.ArtifactTarget{Path: output, Format: "safetensors", Kind: "adapter"},
		Capacity: modelvariant.Capacity{RAMPeakBytes: 8 << 30, VRAMPeakBytes: 12 << 30, GPURequired: true, DiskPaths: []modelvariant.DiskPath{
			{Path: filepath.Join(dir, "out"), Role: "candidate-output", PeakBytes: 2 << 30},
			{Path: filepath.Join(dir, "work"), Role: "checkpoints", PeakBytes: 4 << 30},
		}},
		Rights: testRights(t, dir, "candidate-rights.json"),
	}
}

func testDatasetManifest(t *testing.T, dir string) modelvariant.DatasetManifest {
	t.Helper()
	return modelvariant.DatasetManifest{
		Schema: modelvariant.DatasetSchema, ID: "coding-traces", Revision: strings.Repeat("1", 40), CreatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		Source: "operator-owned traces", License: "CC-BY-4.0", Rights: testRights(t, dir, "dataset-rights.json"),
		Splits: map[string]modelvariant.Split{
			"train":   {Files: []modelvariant.FilePin{testPin(t, dir, "train.jsonl", "train body")}},
			"heldout": {Files: []modelvariant.FilePin{testPin(t, dir, "heldout.jsonl", "heldout body")}},
		},
		Scrub:      modelvariant.ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "operator"},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
}

func testRights(t *testing.T, dir, name string) modelvariant.RightsPin {
	t.Helper()
	body := []byte(`{"license":"Apache-2.0","reviewed":"2026-12-04"}`)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return modelvariant.RightsPin{
		Ref: path, SHA256: hex.EncodeToString(sum[:]), License: "Apache-2.0", Classification: "unrestricted",
		EvidenceURL: "https://example.invalid/license", Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
}

func testPin(t *testing.T, dir, name, body string) modelvariant.FilePin {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body))
	return modelvariant.FilePin{Path: path, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}
}

func testEvaluation(planPath string) modelvariant.EvaluationResult {
	var plan modelvariant.Plan
	body, _ := os.ReadFile(planPath)
	_ = json.Unmarshal(body, &plan)
	return modelvariant.EvaluationResult{
		Schema: modelvariant.EvaluationSchema, JobID: plan.JobID, SuiteID: plan.Evaluation.SuiteID,
		SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: plan.Evaluation.CaseManifestSHA,
		Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest: plan.PrimaryInputSHA(), CandidateDigest: strings.Repeat("5", 64),
		BaseMetrics:      map[string]float64{"pass_rate": 0.70, "refusal_rate": 0.10},
		CandidateMetrics: map[string]float64{"pass_rate": 0.78, "refusal_rate": 0.09},
		Decision:         "pass", RecordedAt: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
	}
}

func writeTestJSON(t *testing.T, path string, value any) {
	t.Helper()
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEnginesQualifyCLI(t *testing.T) {
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	deps.Env = modelvariant.EngineEnv{
		Getenv: func(key string) string {
			if key == "MODEL_FORGE_PEFT_TRAINER" {
				return "/opt/trainer"
			}
			return ""
		},
		LookPath: func(name string) (string, error) { return name, nil },
	}
	if err := runEnginesQualify(deps, []string{"--recipe", "lora-sft", "--gpu", "--platform", "linux/amd64", "--json"}); err != nil {
		t.Fatalf("engines qualify: %v\nstderr: %s", err, errOut.String())
	}
	var qualification modelvariant.Qualification
	if err := json.Unmarshal(out.Bytes(), &qualification); err != nil {
		t.Fatalf("decode qualification: %v\n%s", err, out.String())
	}
	if !qualification.Ready || !qualification.PlatformSupported || !qualification.GPUDetected {
		t.Fatalf("qualification = %+v", qualification)
	}

	out.Reset()
	if err := runEnginesQualify(deps, []string{"--recipe", "lora-sft", "--no-gpu", "--platform", "windows/amd64", "--allow-unqualified", "--json"}); err != nil {
		t.Fatalf("allow-unqualified: %v", err)
	}
	if err := json.Unmarshal(out.Bytes(), &qualification); err != nil {
		t.Fatal(err)
	}
	if qualification.Ready {
		t.Fatalf("qualification unexpectedly ready: %+v", qualification)
	}
	codes := map[string]bool{}
	for _, issue := range qualification.Issues {
		codes[issue.Code] = true
	}
	if !codes["unsupported_platform"] || !codes["gpu_unavailable"] {
		t.Fatalf("issues = %+v", qualification.Issues)
	}
	if err := runEnginesQualify(deps, []string{"--recipe", "lora-sft", "--no-gpu", "--platform", "windows/amd64"}); err == nil {
		t.Fatal("unqualified recipe exited successfully without --allow-unqualified")
	}
}

func TestStorageEntriesMatchResourceContract(t *testing.T) {
	raw, err := os.ReadFile("../../../resource.json")
	if err != nil {
		t.Fatalf("read resource.json: %v", err)
	}
	var document struct {
		Storage struct {
			Entries map[string]struct {
				Subpath     string `json:"subpath"`
				Class       string `json:"class"`
				Regenerable bool   `json:"regenerable"`
			} `json:"entries"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Storage.Entries) != len(declaredStorageEntries) {
		t.Fatalf("resource has %d entries, audit declares %d", len(document.Storage.Entries), len(declaredStorageEntries))
	}
	for _, entry := range declaredStorageEntries {
		declared, ok := document.Storage.Entries[entry.Name]
		if !ok {
			t.Fatalf("audit entry %q is missing from resource.json", entry.Name)
		}
		if declared.Subpath != entry.Subpath || declared.Class != entry.Class || declared.Regenerable != entry.Regenerable {
			t.Fatalf("entry %q drift: resource=%+v audit=%+v", entry.Name, declared, entry)
		}
	}
}

func TestStorageAuditFlagsUndeclared(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ledger"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ledger", "event.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "junk"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "junk", "stray.bin"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	if err := runStorageAudit(deps, []string{"--root", root, "--json"}); err != nil {
		t.Fatalf("storage audit: %v", err)
	}
	var report storageAuditReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Undeclared) != 1 || report.Undeclared[0].Name != "junk" || report.Undeclared[0].Bytes != 5 {
		t.Fatalf("undeclared = %+v", report.Undeclared)
	}
	foundLedger := false
	for _, entry := range report.Entries {
		if entry.Name == "ledger" && entry.Exists && entry.Files == 1 {
			foundLedger = true
		}
	}
	if !foundLedger {
		t.Fatalf("ledger entry not reported: %+v", report.Entries)
	}
}

func TestStoragePruneRemovesOnlyIntermediates(t *testing.T) {
	root := t.TempDir()
	artifact := filepath.Join(root, "artifacts", "job-1")
	if err := os.MkdirAll(artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifact, "model.gguf"), []byte("final"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(artifact, "model.gguf.merged"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifact, "model.gguf.merged", "weights.bin"), []byte("intermediate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifact, "model.f16.gguf"), []byte("intermediate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "work", "smoke-adapter"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "work", "smoke-adapter", "adapter.bin"), []byte("smoke"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	if err := runStoragePrune(deps, []string{"--root", root, "--json"}); err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		CandidateBytes int64 `json:"candidate_bytes"`
		RemovedBytes   int64 `json:"removed_bytes"`
	}
	const expected = 2*len("intermediate") + len("smoke")
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil || receipt.CandidateBytes != int64(expected) || receipt.RemovedBytes != 0 {
		t.Fatalf("wrong preview: %s", out.String())
	}
	out.Reset()
	if err := runStoragePrune(deps, []string{"--root", root, "--confirm", "--json"}); err != nil {
		t.Fatalf("storage prune: %v", err)
	}
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil || receipt.CandidateBytes != int64(expected) || receipt.RemovedBytes != int64(expected) {
		t.Fatalf("wrong applied receipt: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(artifact, "model.gguf")); err != nil {
		t.Fatalf("final artifact was removed: %v", err)
	}
	for _, path := range []string{
		filepath.Join(artifact, "model.gguf.merged"),
		filepath.Join(artifact, "model.f16.gguf"),
		filepath.Join(root, "work", "smoke-adapter"),
	} {
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("intermediate %s was not removed", path)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "artifacts", "storage-prune-receipt.json")); err != nil {
		t.Fatalf("prune receipt missing: %v", err)
	}
}

func TestJobsRunMarksFailedWhenArtifactIsMissing(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, testPlanInput(t, dir))
	trainer := filepath.Join(dir, "no-output-trainer")
	if err := os.WriteFile(trainer, []byte("#!/usr/bin/env bash\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", trainer)

	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	host := admissiontest.NewHost(t, 0)
	deps.Admission = host.Broker
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v", err)
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatalf("jobs create: %v", err)
	}
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--admit", "--json"}); err == nil {
		t.Fatal("jobs run accepted an engine that produced no artifact")
	}
	store, err := openStore(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.Get(context.Background(), testPlanJobID)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != modelvariant.StateFailed {
		t.Fatalf("state = %s, want failed", record.State)
	}
	receiptPath := filepath.Join(root, "artifacts", testPlanJobID, "run-receipt.json")
	body, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "artifact collection failed") {
		t.Fatalf("run receipt missing artifact failure: %s", body)
	}
	if live := host.Live("model-forge:" + testPlanJobID); len(live) != 0 {
		t.Fatalf("claims still held after the run settled: %+v", live)
	}
}
