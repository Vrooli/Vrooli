package serving

import (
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

func TestPlanApplyRollbackLlamaPolicy(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	original := []byte(`{
  "schema_version": 1,
  "roles": {"code.local": {"model": "old-model", "slots": 1}},
  "models": {"old-model": {"bytes": 1, "role": "code.local"}}
}
`)
	if err := os.WriteFile(policyPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "adapter.gguf")
	artifactBody := []byte("GGUF-adapter-bytes")
	if err := os.WriteFile(artifactPath, artifactBody, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(artifactBody)
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), int64(len(artifactBody)))
	plan, err := PlanLlamaCPP(policyPath, projection, LlamaOptions{OutputDir: filepath.Join(dir, "plan")})
	if err != nil {
		t.Fatalf("PlanLlamaCPP: %v", err)
	}
	if plan.Role != "code.local" || plan.ModelID == "" {
		t.Fatalf("plan = %+v", plan)
	}
	var candidate map[string]any
	body, err := os.ReadFile(plan.CandidatePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &candidate); err != nil {
		t.Fatal(err)
	}
	models := candidate["models"].(map[string]any)
	entry, ok := models[plan.ModelID].(map[string]any)
	if !ok {
		t.Fatalf("candidate has no model %q: %s", plan.ModelID, body)
	}
	if entry["artifact_sha256"] != hex.EncodeToString(sum[:]) || entry["license"] != "Apache-2.0" {
		t.Fatalf("candidate model = %+v", entry)
	}
	roles := candidate["roles"].(map[string]any)
	role := roles["code.local"].(map[string]any)
	if role["model"] != plan.ModelID {
		t.Fatalf("role model = %v, want %s", role["model"], plan.ModelID)
	}
	if _, ok := models["old-model"]; !ok {
		t.Fatal("unknown existing model entries were not preserved")
	}

	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	receipt, err := Apply(plan, now)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if receipt.AfterSHA != plan.CandidateSHA256 {
		t.Fatalf("apply receipt = %+v", receipt)
	}
	applied, _ := os.ReadFile(policyPath)
	if string(applied) == string(original) {
		t.Fatal("policy was not changed")
	}
	if _, err := os.Stat(plan.BackupPath); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	rollback, err := Rollback(plan, now)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if rollback.RestoredSHA != plan.BeforeSHA256 {
		t.Fatalf("rollback receipt = %+v", rollback)
	}
	restored, _ := os.ReadFile(policyPath)
	if string(restored) != string(original) {
		t.Fatalf("policy was not restored:\n%s", restored)
	}
}

func TestApplyRefusesChangedPolicy(t *testing.T) {
	dir := t.TempDir()
	policyPath, projection := testFixture(t, dir)
	plan, err := PlanLlamaCPP(policyPath, projection, LlamaOptions{OutputDir: filepath.Join(dir, "plan")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(policyPath, []byte(`{"schema_version":1,"roles":{"code.local":{"model":"other"}},"models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(plan, time.Now()); err == nil {
		t.Fatal("apply accepted a policy that changed after planning")
	}
}

func TestPlanRejectsArtifactDigestMismatch(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(policyPath, []byte(`{"schema_version":1,"roles":{"code.local":{"model":"old"}},"models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "adapter.gguf")
	if err := os.WriteFile(artifactPath, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	projection := testProjection(artifactPath, strings.Repeat("a", 64), 7)
	if _, err := PlanLlamaCPP(policyPath, projection, LlamaOptions{OutputDir: filepath.Join(dir, "plan")}); err == nil {
		t.Fatal("artifact digest mismatch was accepted")
	}
}

func testFixture(t *testing.T, dir string) (string, Projection) {
	t.Helper()
	policyPath := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(policyPath, []byte(`{"schema_version":1,"roles":{"code.local":{"model":"old"}},"models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "adapter.gguf")
	body := []byte("GGUF")
	if err := os.WriteFile(artifactPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return policyPath, testProjection(artifactPath, hex.EncodeToString(sum[:]), int64(len(body)))
}

func testProjection(path, digest string, bytes int64) Projection {
	return Projection{
		Schema: "model-variant-serving-projection/v1", Role: "code.local", VariantID: "variant-1", JobID: "job-1",
		PlanSHA256: strings.Repeat("b", 64),
		Artifact: modelvariant.ArtifactPin{
			ModelID: "variant-1", Source: "model-forge://exp/arm", Revision: strings.Repeat("c", 64), Format: "gguf",
			Files: []modelvariant.FilePin{{Path: path, SHA256: digest, Bytes: bytes}},
			Rights: modelvariant.RightsPin{
				Ref: "/tmp/rights.json", SHA256: strings.Repeat("d", 64), License: "Apache-2.0",
				Classification: "unrestricted", EvidenceURL: "https://example.invalid/license",
				Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
			},
		},
		RuntimeTargets: []modelvariant.RuntimePin{{Name: "llama.cpp", Format: "gguf", Serving: true}},
		Evaluation: modelvariant.EvaluationResult{
			Schema: modelvariant.EvaluationSchema, JobID: "job-1", SuiteID: "suite", SuiteRevision: strings.Repeat("e", 40),
			CaseManifestSHA: strings.Repeat("f", 64), Split: "heldout", GraderRevision: strings.Repeat("1", 40),
			BaseDigest: strings.Repeat("2", 64), CandidateDigest: strings.Repeat("3", 64),
			BaseMetrics: map[string]float64{"pass_rate": 0.5}, CandidateMetrics: map[string]float64{"pass_rate": 0.8},
			Decision: "pass", RecordedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		},
	}
}
