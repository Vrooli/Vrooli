package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func sha(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func writePin(t *testing.T, path string, body []byte) modelvariant.FilePin {
	t.Helper()
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return modelvariant.FilePin{Path: path, SHA256: sha(body), Bytes: int64(len(body))}
}

func transferFixturePlan(t *testing.T) (modelvariant.Plan, map[string][]byte) {
	t.Helper()
	dir := t.TempDir()
	baseBody := []byte("tiny gguf base bytes")
	basePin := writePin(t, filepath.Join(dir, "base.gguf"), baseBody)
	rightsBody := []byte(`{"license":"Apache-2.0","reviewed":"2026-12-05"}`)
	rightsPin := writePin(t, filepath.Join(dir, "rights.json"), rightsBody)
	rights := modelvariant.RightsPin{
		Ref: rightsPin.Path, SHA256: rightsPin.SHA256, License: "Apache-2.0",
		Classification: "unrestricted", EvidenceURL: "https://example.invalid/license",
		Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
	toolBody := []byte("#!/bin/sh\nexit 0\n")
	toolPath := filepath.Join(dir, "llama-quantize")
	if err := os.WriteFile(toolPath, toolBody, 0o700); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog := modelvariant.Catalog{Schema: modelvariant.CatalogSchema, Recipes: map[string]modelvariant.Recipe{
		"quantize-gguf": {
			ID: "quantize-gguf", DisplayName: "GGUF quantize", Kind: modelvariant.KindQuantize, Engine: "llama-quantize",
			Description: "Quantize a pinned GGUF.",
			Inputs:      modelvariant.RecipeInputs{BaseFormats: []string{"gguf"}},
			Parameters:  modelvariant.RecipeParameters{Quantization: "Q4_K_M"},
			Outputs:     modelvariant.RecipeOutputs{Kind: "gguf", Format: "gguf"},
			Requirements: modelvariant.RecipeRequirements{
				Tools: []string{"llama-quantize"},
			},
			Evaluation: modelvariant.RecipeEvaluation{Required: true, PrimaryMetric: "pass_rate"},
			Rights:     modelvariant.RecipeRights{Redistribution: "allowed-with-obligations"},
			Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-05"},
		},
	}}
	plan, err := modelvariant.BuildPlan(modelvariant.BuildInput{
		JobID: "job-remote-1", ExperimentID: "exp-remote", ArmID: "arm-remote", Role: "code.local",
		RecipeID: "quantize-gguf", Catalog: catalog,
		Base: modelvariant.ArtifactPin{
			ModelID: "base/gguf", Source: "https://example.invalid/base", Revision: strings.Repeat("a", 40),
			Format: "gguf", Files: []modelvariant.FilePin{basePin}, Rights: rights,
		},
		Evaluation: modelvariant.EvaluationPin{
			SuiteID: "suite", SuiteRevision: strings.Repeat("b", 40), CaseManifestSHA: strings.Repeat("c", 64),
			Split: "heldout", GraderRevision: strings.Repeat("d", 40), PrimaryMetric: "pass_rate",
		},
		Output: modelvariant.ArtifactTarget{Path: filepath.Join(outDir, "model.gguf"), Format: "gguf", Kind: "gguf"},
		Capacity: modelvariant.Capacity{
			RAMPeakBytes: 1 << 20, GPURequired: false,
			DiskPaths: []modelvariant.DiskPath{{Path: outDir, Role: "candidate-output", PeakBytes: 1 << 20}},
		},
		Rights: rights, BaseRights: rights,
		ToolPins: []modelvariant.ToolPin{{
			Name: "llama-quantize", Version: "test", Executable: toolPath, SHA256: sha(toolBody), Bytes: int64(len(toolBody)),
		}},
		Now: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	return plan, map[string][]byte{basePin.SHA256: baseBody, rightsPin.SHA256: rightsBody, sha(toolBody): toolBody}
}

type mapFetcher struct {
	blobs map[string][]byte
}

func (m mapFetcher) FetchInput(_ context.Context, _ string, digest string, bytes int64, dest string) error {
	body, ok := m.blobs[digest]
	if !ok {
		return errors.New("missing fixture blob")
	}
	if bytes > 0 && int64(len(body)) != bytes {
		return errors.New("fixture blob size mismatch")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dest, body, 0o600)
}

func (m mapFetcher) FetchTool(_ context.Context, digest string, bytes int64, dest string) error {
	body, ok := m.blobs[digest]
	if !ok {
		return errors.New("missing fixture tool")
	}
	if bytes > 0 && int64(len(body)) != bytes {
		return errors.New("fixture tool size mismatch")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dest, body, 0o700)
}

func TestMaterializePlanRewritesPathsAndKeepsDigests(t *testing.T) {
	plan, blobs := transferFixturePlan(t)
	t.Setenv("MODEL_FORGE_LLAMA_QUANTIZE", "")
	if err := os.Remove(plan.Tools[0].Executable); err != nil {
		t.Fatalf("remove source tool: %v", err)
	}
	localRoot := t.TempDir()
	workRoot := t.TempDir()
	local, receipt, err := MaterializePlan(context.Background(), mapFetcher{blobs: blobs}, plan, localRoot, workRoot)
	if err != nil {
		t.Fatalf("MaterializePlan: %v", err)
	}
	if local.PlanSHA256 == plan.PlanSHA256 {
		t.Fatal("local plan digest did not change after path rewriting")
	}
	if receipt.SourcePlanSHA256 != plan.PlanSHA256 || receipt.LocalPlanSHA256 != local.PlanSHA256 {
		t.Fatalf("receipt identities = %+v", receipt)
	}
	wantBase := filepath.Join(workRoot, "inputs", "base", "base.gguf")
	if local.Base.Files[0].Path != wantBase {
		t.Fatalf("base path = %s, want %s", local.Base.Files[0].Path, wantBase)
	}
	if local.Base.Files[0].SHA256 != plan.Base.Files[0].SHA256 {
		t.Fatal("base digest changed")
	}
	if local.Output.Path != filepath.Join(localRoot, "artifacts", plan.JobID, "model.gguf") {
		t.Fatalf("output path = %s", local.Output.Path)
	}
	wantTool := filepath.Join(workRoot, "tools", "llama-quantize")
	if local.Tools[0].Executable != wantTool {
		t.Fatalf("tool path = %s, want %s", local.Tools[0].Executable, wantTool)
	}
	if info, err := os.Stat(wantTool); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("provisioned tool is not executable: %v", err)
	}
	if err := modelvariant.VerifyPlanFiles(local, true); err != nil {
		t.Fatalf("materialized plan files do not verify: %v", err)
	}
	if err := modelvariant.ValidatePlan(local); err != nil {
		t.Fatalf("materialized plan is invalid: %v", err)
	}
}

func TestBlobRoundTripAndDigestRejection(t *testing.T) {
	root := t.TempDir()
	body := []byte("artifact bytes")
	digest := sha(body)
	blob, err := PutBlob(root, digest, int64(len(body)), bytes.NewReader(body))
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	if blob.SHA256 != digest || blob.Bytes != int64(len(body)) {
		t.Fatalf("blob = %+v", blob)
	}
	if !HasBlob(root, digest) {
		t.Fatal("blob is not present")
	}
	file, size, err := OpenBlob(root, digest)
	if err != nil {
		t.Fatalf("OpenBlob: %v", err)
	}
	read, _ := os.ReadFile(filepath.Join(BlobDir(root), digest))
	_ = file.Close()
	if !bytes.Equal(read, body) || size != int64(len(body)) {
		t.Fatalf("stored bytes = %q (%d)", read, size)
	}
	if _, err := PutBlob(root, strings.Repeat("0", 64), int64(len(body)), bytes.NewReader(body)); err == nil {
		t.Fatal("mismatched digest was accepted")
	}
	if _, err := PutBlob(root, digest, int64(len(body))+1, bytes.NewReader(body)); err == nil {
		t.Fatal("mismatched size was accepted")
	}
}

func TestTransportServesPlanInputsAndCollectsArtifacts(t *testing.T) {
	root := t.TempDir()
	_, _, client := testServer(t, root)
	ctx := context.Background()
	plan, blobs := transferFixturePlan(t)
	store, err := modelvariant.NewFileStore(filepath.Join(root, "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := modelvariant.NewRecord(plan, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Register(ctx, Worker{ID: "remote-1", Hostname: "h", Platform: "linux/amd64"}); err != nil {
		t.Fatal(err)
	}
	remote, err := client.JobPlan(ctx, plan.JobID)
	if err != nil {
		t.Fatalf("JobPlan: %v", err)
	}
	if remote.PlanSHA256 != plan.PlanSHA256 {
		t.Fatalf("remote plan digest = %s", remote.PlanSHA256)
	}
	var base modelvariant.FilePin
	for _, file := range remote.Base.Files {
		if strings.HasSuffix(file.Path, ".gguf") {
			base = file
		}
	}
	dest := filepath.Join(t.TempDir(), "base.gguf")
	if err := client.FetchInput(ctx, plan.JobID, base.SHA256, base.Bytes, dest); err != nil {
		t.Fatalf("FetchInput: %v", err)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, blobs[base.SHA256]) {
		t.Fatalf("fetched input = %q", got)
	}

	artifact := []byte("quantized output")
	artifactDigest := sha(artifact)
	if _, err := client.PutBlob(ctx, artifactDigest, int64(len(artifact)), bytes.NewReader(artifact)); err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	manifest, err := client.PostResult(ctx, plan.JobID, ResultUpload{
		WorkerID: "remote-1", State: "exported", LocalPlanSHA256: strings.Repeat("f", 64),
		Artifacts:  []ArtifactUpload{{Path: "model.gguf", SHA256: artifactDigest, Bytes: int64(len(artifact))}},
		ReportedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("PostResult: %v", err)
	}
	if manifest.JobID != plan.JobID || len(manifest.Artifacts) != 1 || manifest.SourcePlanSHA256 != plan.PlanSHA256 {
		t.Fatalf("manifest = %+v", manifest)
	}
	stored, err := client.Result(ctx, plan.JobID)
	if err != nil || stored.Artifacts[0].SHA256 != artifactDigest {
		t.Fatalf("stored result = %+v, %v", stored, err)
	}
	collectedManifest, err := client.MarkResultCollected(ctx, plan.JobID)
	if err != nil || !collectedManifest.Collected || collectedManifest.CollectedAt == nil {
		t.Fatalf("mark collected = %+v, %v", collectedManifest, err)
	}
	collected := filepath.Join(t.TempDir(), "model.gguf")
	if err := client.GetBlob(ctx, artifactDigest, collected); err != nil {
		t.Fatalf("GetBlob: %v", err)
	}
	if got, _ := os.ReadFile(collected); !bytes.Equal(got, artifact) {
		t.Fatalf("collected artifact = %q", got)
	}
}

func TestToolEnvironmentMapsPinnedExecutables(t *testing.T) {
	env := ToolEnvironment([]modelvariant.ToolPin{
		{Name: "llama-quantize", Executable: "/worker/tools/llama-quantize"},
		{Name: "peft-sft", Executable: "/worker/tools/peft-trainer"},
		{Name: "unknown", Executable: "/worker/tools/unknown"},
	})
	if env["MODEL_FORGE_LLAMA_QUANTIZE"] != "/worker/tools/llama-quantize" {
		t.Fatalf("quantize env = %q", env["MODEL_FORGE_LLAMA_QUANTIZE"])
	}
	if env["MODEL_FORGE_PEFT_TRAINER"] != "/worker/tools/peft-trainer" {
		t.Fatalf("trainer env = %q", env["MODEL_FORGE_PEFT_TRAINER"])
	}
	if len(env) != 2 {
		t.Fatalf("unknown tool was mapped: %v", env)
	}
}
