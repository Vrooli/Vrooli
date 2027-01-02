package forge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestExperimentCommandsRankAndPromote(t *testing.T) {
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

	first := seedQualifiedJob(t, deps, dir, root, "job-exp-a", "arm-a", strings.Repeat("5", 64), 0.80)
	second := seedQualifiedJob(t, deps, dir, root, "job-exp-b", "arm-b", strings.Repeat("6", 64), 0.70)
	if first.Plan.ExperimentID != second.Plan.ExperimentID {
		t.Fatalf("fixture experiments differ: %s vs %s", first.Plan.ExperimentID, second.Plan.ExperimentID)
	}

	out.Reset()
	if err := runExperimentsCreate(deps, []string{"--job", "job-exp-a", "--description", "compare two arms", "--json"}); err != nil {
		t.Fatalf("experiments create: %v\nstderr: %s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"id": "exp-workflow-1"`) {
		t.Fatalf("create output = %s", out.String())
	}
	if err := runExperimentsAddArm(deps, []string{"--id", "exp-workflow-1", "--job", "job-exp-b", "--json"}); err != nil {
		t.Fatalf("experiments add-arm: %v", err)
	}
	out.Reset()
	if err := runExperimentsCompare(deps, []string{"--id", "exp-workflow-1", "--json"}); err != nil {
		t.Fatalf("experiments compare: %v", err)
	}
	var compareOut struct {
		Comparison struct {
			Winner  string   `json:"winner"`
			Ranking []string `json:"ranking"`
			Digest  string   `json:"digest"`
		} `json:"comparison"`
		Path string `json:"path"`
	}
	if err := json.Unmarshal(out.Bytes(), &compareOut); err != nil {
		t.Fatalf("decode compare: %v\n%s", err, out.String())
	}
	if compareOut.Comparison.Winner != "job-exp-a" || len(compareOut.Comparison.Ranking) != 2 {
		t.Fatalf("comparison = %+v", compareOut.Comparison)
	}
	if compareOut.Comparison.Digest == "" || compareOut.Path == "" {
		t.Fatalf("comparison missing digest or path: %+v", compareOut)
	}
	if err := runExperimentsPromote(deps, []string{"--id", "exp-workflow-1", "--json"}); err != nil {
		t.Fatalf("experiments promote: %v", err)
	}
	catalog, err := openCatalog(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	current, ok, err := catalog.Current("code.local")
	if err != nil || !ok {
		t.Fatalf("read promoted variant: %v", err)
	}
	if current.JobID != "job-exp-a" || current.ExperimentID != "exp-workflow-1" {
		t.Fatalf("promoted variant = %+v", current)
	}
}

func TestStudioReportCLI(t *testing.T) {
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
	seedQualifiedJob(t, deps, dir, root, "job-studio", "arm-studio", strings.Repeat("5", 64), 0.80)
	if err := runExperimentsCreate(deps, []string{"--job", "job-studio"}); err != nil {
		t.Fatal(err)
	}
	if err := runExperimentsCompare(deps, []string{"--id", "exp-workflow-1"}); err != nil {
		t.Fatal(err)
	}
	if err := runVariantsPromote(deps, []string{"--job", "job-studio"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runStudioReport(deps, []string{"--json"}); err != nil {
		t.Fatalf("studio report: %v\nstderr: %s", err, errOut.String())
	}
	var report struct {
		Jobs struct {
			Total int `json:"total"`
		} `json:"jobs"`
		Experiments struct {
			Items []struct {
				ID     string `json:"id"`
				Winner string `json:"winner"`
			} `json:"items"`
		} `json:"experiments"`
		Variants struct {
			Current map[string]string `json:"current"`
		} `json:"variants"`
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode studio report: %v\n%s", err, out.String())
	}
	if report.Jobs.Total != 1 {
		t.Fatalf("jobs = %+v", report.Jobs)
	}
	if len(report.Experiments.Items) != 1 || report.Experiments.Items[0].Winner != "job-studio" {
		t.Fatalf("experiments = %+v", report.Experiments)
	}
	if report.Variants.Current["code.local"] != "job-studio" {
		t.Fatalf("variants = %+v", report.Variants)
	}
	htmlPath := filepath.Join(dir, "studio.html")
	if err := runStudioReport(deps, []string{"--format", "html", "--out", htmlPath}); err != nil {
		t.Fatalf("studio html: %v", err)
	}
	body, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Model transformation studio", "job-studio", "exp-workflow-1"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("HTML report missing %q", want)
		}
	}
}

func TestExperimentPromoteRejectsIneligibleOverride(t *testing.T) {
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
	seedQualifiedJob(t, deps, dir, root, "job-a", "arm-a", strings.Repeat("5", 64), 0.80)
	seedQualifiedJob(t, deps, dir, root, "job-b", "arm-b", strings.Repeat("6", 64), 0.70)
	seedQualifiedJob(t, deps, dir, root, "job-c", "arm-c", strings.Repeat("7", 64), 0.60)
	if err := runExperimentsCreate(deps, []string{"--job", "job-a"}); err != nil {
		t.Fatal(err)
	}
	if err := runExperimentsAddArm(deps, []string{"--id", "exp-workflow-1", "--job", "job-b"}); err != nil {
		t.Fatal(err)
	}
	// job-c belongs to the same experiment but is not attached.
	if err := runExperimentsPromote(deps, []string{"--id", "exp-workflow-1", "--job", "job-c"}); err == nil {
		t.Fatal("promoted an arm that was not attached")
	}
}

func seedQualifiedJob(t *testing.T, deps Deps, dir, root, jobID, armID, candidateDigest string, passRate float64) modelvariant.JobRecord {
	t.Helper()
	input := testPlanInput(t, dir)
	input.JobID = jobID
	input.ArmID = armID
	input.Output.Path = filepath.Join(dir, "out", jobID+".safetensors")
	inputPath := filepath.Join(dir, jobID+"-input.json")
	planPath := filepath.Join(dir, jobID+"-plan.json")
	writeTestJSON(t, inputPath, input)
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath, "--skip-file-verification"}); err != nil {
		t.Fatalf("plans create %s: %v", jobID, err)
	}
	plan, err := readPlan(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatalf("jobs create %s: %v", jobID, err)
	}
	journal, err := openStore(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := journal.Transition(ctx, jobID, modelvariant.StatePlanned, modelvariant.StateAdmitted, "test admission", "", "", deps.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Transition(ctx, jobID, modelvariant.StateAdmitted, modelvariant.StateRunning, "test run", "", "", deps.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Transition(ctx, jobID, modelvariant.StateRunning, modelvariant.StateExported, "test export", "", "", deps.Now()); err != nil {
		t.Fatal(err)
	}
	evaluation := modelvariant.EvaluationResult{
		Schema: modelvariant.EvaluationSchema, JobID: jobID,
		SuiteID: plan.Evaluation.SuiteID, SuiteRevision: plan.Evaluation.SuiteRevision,
		CaseManifestSHA: plan.Evaluation.CaseManifestSHA, Split: plan.Evaluation.Split,
		GraderRevision: plan.Evaluation.GraderRevision,
		BaseDigest:     plan.PrimaryInputSHA(), CandidateDigest: candidateDigest,
		BaseMetrics:      map[string]float64{"pass_rate": 0.50, "refusal_rate": 0.10},
		CandidateMetrics: map[string]float64{"pass_rate": passRate, "refusal_rate": 0.09},
		Decision:         "pass", RecordedAt: deps.Now(),
	}
	payload := []byte("artifact-" + jobID)
	if err := os.MkdirAll(filepath.Dir(input.Output.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input.Output.Path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactSum := sha256.Sum256(payload)
	artifact := modelvariant.ArtifactPin{
		ModelID: "candidate-" + jobID, Source: "model-forge://test/" + jobID, Revision: strings.Repeat("8", 40),
		Format: "safetensors", Files: []modelvariant.FilePin{{Path: input.Output.Path, SHA256: hex.EncodeToString(artifactSum[:]), Bytes: int64(len(payload))}},
		Rights: plan.Rights,
	}
	if _, err := journal.SetResult(ctx, jobID, modelvariant.JobResult{Status: "evaluated", Artifact: &artifact, Evaluation: &evaluation}, deps.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Transition(ctx, jobID, modelvariant.StateExported, modelvariant.StateEvaluated, "test evaluation", "", "", deps.Now()); err != nil {
		t.Fatal(err)
	}
	record, err := journal.Transition(ctx, jobID, modelvariant.StateEvaluated, modelvariant.StateQualified, "test gate passed", "", "", deps.Now())
	if err != nil {
		t.Fatal(err)
	}
	if record.State != modelvariant.StateQualified {
		t.Fatalf("record state = %s", record.State)
	}
	return record
}
