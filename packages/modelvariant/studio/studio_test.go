package studio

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
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/serving"
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/worker"
)

func TestBuildEmptyRoot(t *testing.T) {
	report, err := Build(context.Background(), t.TempDir(), time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if report.Jobs.Total != 0 || len(report.Attention) != 0 {
		t.Fatalf("report = %+v", report)
	}
}

func TestBuildReportsInvalidLedgerEntryWithoutTrustingItsFields(t *testing.T) {
	root := t.TempDir()
	jobsDir := filepath.Join(root, "ledger", "jobs")
	if err := os.MkdirAll(jobsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	corrupt := map[string]any{
		"schema": modelvariant.Schema, "job_id": "job-forged", "state": "qualified",
		"plan_sha256": strings.Repeat("a", 64), "plan": map[string]any{
			"job_id": "job-forged", "plan_sha256": strings.Repeat("b", 64),
			"role": "trusted-looking-role", "recipe": map[string]any{"id": "trusted-looking-recipe"},
		},
	}
	body, err := json.Marshal(corrupt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobsDir, "job-forged.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := Build(context.Background(), root, time.Now().UTC())
	if err != nil {
		t.Fatalf("Build should tolerate one invalid job: %v", err)
	}
	if report.Jobs.Total != 0 || report.Jobs.ByState["qualified"] != 0 || len(report.Jobs.Items) != 0 {
		t.Fatalf("invalid job leaked into trusted projection: %+v", report.Jobs)
	}
	if report.Jobs.Invalid != 1 || len(report.Jobs.InvalidJobs) != 1 || report.Jobs.InvalidJobs[0].File != "job-forged.json" {
		t.Fatalf("invalid job not identified: %+v", report.Jobs)
	}
	if !strings.Contains(report.Jobs.InvalidJobs[0].Error, "plan digest") || len(report.Attention) == 0 {
		t.Fatalf("invalid job diagnostic missing: %+v", report)
	}
}

func TestBuildCatalogAndServingSections(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	catalog, err := variantcatalog.NewStore(filepath.Join(root, "catalog", "variants.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog.Now = func() time.Time { return now }
	if _, err := catalog.Promote(testVariant(root)); err != nil {
		t.Fatal(err)
	}
	planDir := filepath.Join(root, "catalog", "serving", "code.local-ollama")
	if err := os.MkdirAll(planDir, 0o700); err != nil {
		t.Fatal(err)
	}
	plan := serving.Plan{
		Schema: serving.Schema, Target: serving.TargetOllama, Role: "code.local",
		ModelID: "<script>alert(1)</script>", VariantID: "v1", CreatedAt: now,
		PolicyPath: "/tmp/policy.json", CandidatePath: "/tmp/candidate.json", BackupPath: "/tmp/backup.json",
	}
	body, _ := json.MarshalIndent(plan, "", "  ")
	if err := os.WriteFile(filepath.Join(planDir, "serving-plan.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(planDir, "apply-receipt.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	unapplied := filepath.Join(root, "catalog", "serving", "write.default-ai-gateway")
	if err := os.MkdirAll(unapplied, 0o700); err != nil {
		t.Fatal(err)
	}
	plan2 := serving.Plan{Schema: serving.Schema, Target: serving.TargetAIGateway, Role: "write.default", Provider: "ollama", ResourceRole: "write.default", VariantID: "v2", CreatedAt: now}
	body2, _ := json.MarshalIndent(plan2, "", "  ")
	if err := os.WriteFile(filepath.Join(unapplied, "serving-plan.json"), body2, 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := Build(context.Background(), root, now)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(report.Variants.Variants) != 1 || report.Variants.Current["code.local"] != "v1" {
		t.Fatalf("variants = %+v", report.Variants)
	}
	if len(report.Serving.Items) != 2 {
		t.Fatalf("serving = %+v", report.Serving.Items)
	}
	foundUnapplied := false
	for _, note := range report.Attention {
		if strings.Contains(note, "write.default") && strings.Contains(note, "not been applied") {
			foundUnapplied = true
		}
	}
	if !foundUnapplied {
		t.Fatalf("attention = %+v", report.Attention)
	}
	var text bytes.Buffer
	if err := RenderText(&text, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "code.local") || !strings.Contains(text.String(), "ATTENTION") {
		t.Fatalf("text report = %s", text.String())
	}
	var html bytes.Buffer
	if err := RenderHTML(&html, report); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html.String(), "<script>alert(1)</script>") {
		t.Fatal("HTML report did not escape a model id")
	}
	if !strings.Contains(html.String(), "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("HTML report did not contain the escaped model id: %s", html.String())
	}
}

func testVariant(root string) variantcatalog.Variant {
	rights := modelvariant.RightsPin{
		Ref: filepath.Join(root, "rights.json"), SHA256: strings.Repeat("c", 64),
		License: "Apache-2.0", Classification: "unrestricted",
		Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
	return variantcatalog.Variant{
		ID: "v1", JobID: "job-1", PlanSHA256: strings.Repeat("a", 64), ExperimentID: "exp-1",
		ArmID: "arm-1", Role: "code.local", Recipe: "lora-sft",
		Artifact: modelvariant.ArtifactPin{
			ModelID: "model-1", Source: "model-forge://test", Revision: strings.Repeat("b", 40),
			Format: "safetensors",
			Files:  []modelvariant.FilePin{{Path: filepath.Join(root, "adapter.safetensors"), SHA256: strings.Repeat("d", 64), Bytes: 1}},
			Rights: rights,
		},
		Evaluation: modelvariant.EvaluationResult{
			Schema: modelvariant.EvaluationSchema, JobID: "job-1", SuiteID: "suite",
			SuiteRevision: strings.Repeat("e", 40), CaseManifestSHA: strings.Repeat("f", 64),
			Split: "heldout", GraderRevision: strings.Repeat("1", 40),
			BaseDigest: strings.Repeat("2", 64), CandidateDigest: strings.Repeat("d", 64),
			BaseMetrics: map[string]float64{"pass_rate": 0.5}, CandidateMetrics: map[string]float64{"pass_rate": 0.8},
			Decision: "pass", RecordedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		},
		RuntimeTargets: []modelvariant.RuntimePin{{Name: "ollama", Format: "safetensors", Serving: true}},
	}
}

func TestBuildIncludesAdaptersAndAttention(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	store, err := adaptercatalog.NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	store.Now = func() time.Time { return now }
	adapter := testStudioAdapter(t, root, now)
	adapter.Ready = false
	adapter.Pending = "target modules are not pinned"
	if _, err := store.Register(context.Background(), adapter); err != nil {
		t.Fatal(err)
	}
	report, err := Build(context.Background(), root, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Adapters.Items) != 1 || report.Adapters.Items[0].ID != "adapter-1" {
		t.Fatalf("adapters = %+v", report.Adapters.Items)
	}
	found := false
	for _, note := range report.Attention {
		if strings.Contains(note, "adapter adapter-1 is not ready") {
			found = true
		}
	}
	if !found {
		t.Fatalf("attention = %+v", report.Attention)
	}
	var html bytes.Buffer
	if err := RenderHTML(&html, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.String(), "adapter-1") || !strings.Contains(html.String(), "target modules are not pinned") {
		t.Fatalf("HTML report missing adapter: %s", html.String())
	}
}

func testStudioAdapter(t *testing.T, root string, now time.Time) adaptercatalog.Adapter {
	t.Helper()
	path := filepath.Join(root, "adapter.safetensors")
	body := []byte("adapter")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	rights := modelvariant.RightsPin{
		Ref: filepath.Join(root, "rights.json"), SHA256: strings.Repeat("a", 64),
		License: "Apache-2.0", Classification: "unrestricted",
		Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
	return adaptercatalog.Adapter{
		Schema: adaptercatalog.Schema, ID: "adapter-1", Kind: adaptercatalog.KindLoRA,
		BaseModelID: "base", BaseDigest: strings.Repeat("1", 64), Format: "safetensors",
		TargetModules: []string{"q_proj"}, Rank: 8, Alpha: 16,
		Serving: adaptercatalog.ServingMatrix(adaptercatalog.KindLoRA, "safetensors"),
		Artifact: modelvariant.ArtifactPin{
			ModelID: "adapter-1", Source: "model-forge://test", Revision: strings.Repeat("2", 40), Format: "safetensors",
			Files:  []modelvariant.FilePin{{Path: path, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}},
			Rights: rights,
		},
		Rights: rights, JobID: "job-1", VariantID: "variant-1", Ready: true,
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
		CreatedAt:  now,
	}
}

func TestBuildIncludesWorkersAndAssignments(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	bundle, err := worker.BuildRuntimeBundle(worker.RuntimeBundle{
		Platform: "linux/amd64",
		Python:   worker.RuntimePython{Version: "3.11.8", Executable: "/usr/bin/python3"},
		Packages: []worker.RuntimePackage{{Name: "torch", Version: "2.4.1"}},
		Engines:  []worker.RuntimeEngine{{Name: "peft", Version: "0.12.0"}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.SaveRuntimeBundle(root, bundle); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Register(root, worker.Worker{ID: "worker-a", Hostname: "host-a", Platform: "linux/amd64", GPUCount: 1, Runtime: bundle.SHA256, TTLSeconds: 300}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Dispatch(root, worker.Assignment{
		JobID: "job-1", WorkerID: "worker-a", PlanSHA256: strings.Repeat("a", 64), Role: "code.local",
	}, time.Minute, false, now); err != nil {
		t.Fatal(err)
	}
	report, err := Build(context.Background(), root, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Workers.Items) != 1 || report.Workers.Items[0].ID != "worker-a" {
		t.Fatalf("workers = %+v", report.Workers.Items)
	}
	if report.Workers.Items[0].Runtime != bundle.SHA256 {
		t.Fatalf("worker runtime = %q", report.Workers.Items[0].Runtime)
	}
	if len(report.Runtimes.Items) != 1 || report.Runtimes.Items[0].SHA256 != bundle.SHA256 || report.Runtimes.Items[0].Python != "3.11.8" {
		t.Fatalf("runtimes = %+v", report.Runtimes.Items)
	}
	if len(report.Workers.Assignments) != 1 || report.Workers.Assignments[0].WorkerID != "worker-a" {
		t.Fatalf("assignments = %+v", report.Workers.Assignments)
	}
	var text bytes.Buffer
	if err := RenderText(&text, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "WORKERS") || !strings.Contains(text.String(), "worker-a") {
		t.Fatalf("text report = %s", text.String())
	}
	if !strings.Contains(text.String(), "RUNTIMES") || !strings.Contains(text.String(), "peft=0.12.0") {
		t.Fatalf("runtime section missing from text report = %s", text.String())
	}
}

// [REQ:MS-IMAGE-001]
func TestBuildIncludesImageAdapterHandoffs(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(root, "catalog", "serving", "image.character-image-tools")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	handoff := serving.ImageAdapterHandoff{
		Schema: serving.ImageAdapterSchema, VariantID: "variant-image", JobID: "job-image",
		PlanSHA256: strings.Repeat("a", 64),
		Adapter: serving.ImageAdapterEntry{
			ID: "model-forge-variant-image", Name: "Image LoRA", Kind: "lora", Architecture: "sd15",
			ScaleRange: serving.ScaleRange{Min: 0, Max: 2, Default: 1}, Ready: false, Enabled: false,
			Pending: "attended GPU run required",
		},
		CreatedAt: now,
	}
	body, _ := json.MarshalIndent(handoff, "", "  ")
	path := filepath.Join(dir, "image-adapter-handoff.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := Build(context.Background(), root, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ImageAdapters.Items) != 1 || report.ImageAdapters.Items[0].ID != handoff.Adapter.ID {
		t.Fatalf("image adapters = %+v", report.ImageAdapters.Items)
	}
	if report.ImageAdapters.Items[0].Imported {
		t.Fatal("handoff was reported imported without a receipt")
	}
	foundAttention := false
	for _, note := range report.Attention {
		if strings.Contains(note, "has not been imported") {
			foundAttention = true
		}
	}
	if !foundAttention {
		t.Fatalf("attention = %+v", report.Attention)
	}
	if err := os.WriteFile(path+".import-receipt.json", []byte(`{"schema":"image-tools.adapter-bundle-import/v1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err = Build(context.Background(), root, now)
	if err != nil {
		t.Fatal(err)
	}
	if !report.ImageAdapters.Items[0].Imported || report.ImageAdapters.Items[0].ReceiptPath == "" {
		t.Fatalf("import receipt was not projected: %+v", report.ImageAdapters.Items[0])
	}
	proof := map[string]any{
		"schema": "image-tools.adapter-execution-proof/v1", "operator": "agent:test",
		"generated_at": now.Format(time.RFC3339),
	}
	proofBody, _ := json.Marshal(proof)
	if err := os.WriteFile(filepath.Join(dir, "adapter-execution-proof.json"), proofBody, 0o600); err != nil {
		t.Fatal(err)
	}
	report, err = Build(context.Background(), root, now)
	if err != nil {
		t.Fatal(err)
	}
	item := report.ImageAdapters.Items[0]
	if !item.ProofPresent || item.ProofOperator != "agent:test" || item.Ready {
		t.Fatalf("execution proof was not projected correctly: %+v", item)
	}
	var text bytes.Buffer
	if err := RenderText(&text, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "IMAGE ADAPTERS") {
		t.Fatalf("text report = %s", text.String())
	}
}

// [REQ:MS-MEASURE-001]
func TestReadMeasurementFromTrainingReceipt(t *testing.T) {
	root := t.TempDir()
	artifactDir := filepath.Join(root, "artifacts", "job-measured")
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(artifactDir, "adapter", "training_receipt.json")
	if err := os.MkdirAll(filepath.Dir(receiptPath), 0o700); err != nil {
		t.Fatal(err)
	}
	receipt := map[string]any{
		"elapsed_seconds": 206.5,
		"resources": map[string]any{
			"device": "RTX Test", "peak_vram_allocated_bytes": 5098437632, "peak_vram_reserved_bytes": 5702156288,
		},
		"throughput":       map[string]any{"tokens_per_second": 2747.1},
		"data":             map[string]any{"rows": 910, "tokens": 567336},
		"parameters_total": 1545893376, "parameters_trainable": 2179072,
		"environment": map[string]any{"torch": "2.12.1", "peft": "0.22.0"},
	}
	body, _ := json.Marshal(receipt)
	if err := os.WriteFile(receiptPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	run := map[string]any{"output": map[string]any{"files": []map[string]any{{"path": receiptPath, "sha256": strings.Repeat("a", 64), "bytes": int64(len(body))}}}}
	runBody, _ := json.Marshal(run)
	if err := os.WriteFile(filepath.Join(artifactDir, "run-receipt.json"), runBody, 0o600); err != nil {
		t.Fatal(err)
	}
	measurement, err := readMeasurement(root, "job-measured")
	if err != nil {
		t.Fatalf("readMeasurement: %v", err)
	}
	if measurement == nil || measurement.Kind != "peft-training" || measurement.Rows != 910 || measurement.TokensPerSecond != 2747.1 {
		t.Fatalf("measurement = %+v", measurement)
	}
	if measurement.PeakVRAMReservedBytes != 5702156288 || measurement.ParametersTrainable != 2179072 {
		t.Fatalf("measurement = %+v", measurement)
	}
	var text bytes.Buffer
	report := Report{
		Schema: Schema, Root: root, GeneratedAt: time.Now().UTC(),
		Jobs: JobSection{Total: 1, ByState: map[string]int{"exported": 1}, Items: []JobItem{{
			JobID: "job-measured", State: "exported", Recipe: "lora-sft", Measurement: measurement,
		}}},
	}
	if err := RenderText(&text, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "MEASURED RESOURCES") || !strings.Contains(text.String(), "5.31 GiB") {
		t.Fatalf("text = %s", text.String())
	}
	var html bytes.Buffer
	if err := RenderHTML(&html, report); err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	if !strings.Contains(html.String(), "Measured resources") || !strings.Contains(html.String(), "5.31 GiB") {
		t.Fatalf("html = %s", html.String())
	}
}

// [REQ:MS-MEASURE-001]
func TestReadMeasurementRecognizesAbliterationReceipt(t *testing.T) {
	root := t.TempDir()
	artifactDir := filepath.Join(root, "artifacts", "job-ablit")
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(artifactDir, "model", "abliteration_receipt.json")
	if err := os.MkdirAll(filepath.Dir(receiptPath), 0o700); err != nil {
		t.Fatal(err)
	}
	receipt := map[string]any{
		"elapsed_seconds": 15.2, "strength": 0.5, "modified_modules": 56,
		"resources":   map[string]any{"peak_vram_reserved_bytes": 3175088128},
		"environment": map[string]any{"torch": "2.12.1"},
	}
	body, _ := json.Marshal(receipt)
	if err := os.WriteFile(receiptPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	run := map[string]any{"output": map[string]any{"files": []map[string]any{{"path": receiptPath, "sha256": strings.Repeat("b", 64), "bytes": int64(len(body))}}}}
	runBody, _ := json.Marshal(run)
	if err := os.WriteFile(filepath.Join(artifactDir, "run-receipt.json"), runBody, 0o600); err != nil {
		t.Fatal(err)
	}
	measurement, err := readMeasurement(root, "job-ablit")
	if err != nil {
		t.Fatalf("readMeasurement: %v", err)
	}
	if measurement == nil || measurement.Kind != "abliteration" || measurement.Strength != 0.5 || measurement.ModifiedModules != 56 {
		t.Fatalf("measurement = %+v", measurement)
	}
}

func TestReadMeasurementWithoutRunReceiptIsEmpty(t *testing.T) {
	measurement, err := readMeasurement(t.TempDir(), "missing")
	if err != nil || measurement != nil {
		t.Fatalf("measurement = %+v err = %v", measurement, err)
	}
}
