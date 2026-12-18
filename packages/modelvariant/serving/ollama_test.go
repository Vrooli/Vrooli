package serving

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeOllamaInventory struct {
	models map[string]OllamaModel
}

func (f fakeOllamaInventory) LookupModel(_ context.Context, name string) (OllamaModel, error) {
	if model, ok := f.models[name]; ok {
		return model, nil
	}
	return OllamaModel{}, errors.New("tag not installed")
}

func TestPlanOllamaPolicyApplyRollback(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	original := ollamaPolicyFixture()
	if err := os.WriteFile(policyPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	body := []byte("variant adapter")
	if err := os.WriteFile(artifactPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), int64(len(body)))
	inventory := fakeOllamaInventory{models: map[string]OllamaModel{
		"model-forge/variant-1": {Name: "model-forge/variant-1", Digest: strings.Repeat("9", 64), Size: 4_000_000_000},
	}}
	plan, err := PlanOllama(context.Background(), policyPath, projection, OllamaOptions{
		OutputDir: filepath.Join(dir, "plan"), ObservedAt: "2026-12-04",
	}, inventory)
	if err != nil {
		t.Fatalf("PlanOllama: %v", err)
	}
	if plan.Target != TargetOllama || plan.ModelID != "model-forge/variant-1" || plan.BaseModelID != "base:latest" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.RightsRevision != "ollama-manifest:sha256:"+strings.Repeat("9", 64) {
		t.Fatalf("rights revision = %q", plan.RightsRevision)
	}
	bodyBytes, err := os.ReadFile(plan.CandidatePath)
	if err != nil {
		t.Fatal(err)
	}
	var candidate map[string]any
	if err := json.Unmarshal(bodyBytes, &candidate); err != nil {
		t.Fatal(err)
	}
	roles := candidate["roles"].(map[string]any)
	role := roles["code.local"].(map[string]any)
	if role["model"] != "model-forge/variant-1" {
		t.Fatalf("role = %+v", role)
	}
	if method, _ := role["custom_role_field"].(string); method != "keep" {
		t.Fatal("unknown role fields were not preserved")
	}
	models := candidate["models"].(map[string]any)
	model := models["model-forge/variant-1"].(map[string]any)
	identity := model["runtime_identity"].(map[string]any)
	if identity["digest"] != strings.Repeat("9", 64) || identity["source"] != "ollama /api/tags" {
		t.Fatalf("runtime identity = %+v", identity)
	}
	rights := model["rights"].(map[string]any)
	if rights["license_id"] != "Apache-2.0" || rights["artifact_id"] != "model-forge/job-1" {
		t.Fatalf("rights = %+v", rights)
	}
	if _, ok := models["base:latest"]; !ok {
		t.Fatal("base model entry was removed")
	}
	constraints := candidate["constraints"].(map[string]any)
	if !containsString(constraints["provenance_source_kinds"], "model_forge") {
		t.Fatal("model_forge provenance kind was not added")
	}

	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if _, err := Apply(plan, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	applied, _ := os.ReadFile(policyPath)
	if string(applied) == string(original) {
		t.Fatal("policy was not changed")
	}
	if _, err := Rollback(plan, now); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	restored, _ := os.ReadFile(policyPath)
	if string(restored) != string(original) {
		t.Fatal("policy was not restored byte-for-byte")
	}
}

func TestPlanOllamaRequiresInstalledTag(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(policyPath, ollamaPolicyFixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	if err := os.WriteFile(artifactPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 1)
	_, err := PlanOllama(context.Background(), policyPath, projection, OllamaOptions{
		OutputDir: filepath.Join(dir, "plan"), ObservedAt: "2026-12-04",
	}, fakeOllamaInventory{})
	if err == nil || !strings.Contains(err.Error(), "verify Ollama tag") {
		t.Fatalf("error = %v, want a live-inventory refusal", err)
	}
}

func TestPlanOllamaCreatesRoleFromBaseModel(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(policyPath, ollamaPolicyFixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	if err := os.WriteFile(artifactPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 1)
	projection.Role = "code.experimental"
	inventory := fakeOllamaInventory{models: map[string]OllamaModel{
		"model-forge/variant-1": {Name: "model-forge/variant-1", Digest: strings.Repeat("9", 64), Size: 1},
	}}
	if _, err := PlanOllama(context.Background(), policyPath, projection, OllamaOptions{
		OutputDir: filepath.Join(dir, "plan"), BaseModel: "base:latest", ObservedAt: "2026-12-04",
	}, inventory); err == nil {
		t.Fatal("a missing role was created without --create-role")
	}
	plan, err := PlanOllama(context.Background(), policyPath, projection, OllamaOptions{
		OutputDir: filepath.Join(dir, "plan"), BaseModel: "base:latest", CreateRole: true, ObservedAt: "2026-12-04",
		RequiredCapabilities: []string{"generate", "chat"}, Preference: 30,
	}, inventory)
	if err != nil {
		t.Fatalf("PlanOllama: %v", err)
	}
	body, _ := os.ReadFile(plan.CandidatePath)
	var candidate map[string]any
	if err := json.Unmarshal(body, &candidate); err != nil {
		t.Fatal(err)
	}
	role := candidate["roles"].(map[string]any)["code.experimental"].(map[string]any)
	if role["model"] != "model-forge/variant-1" || role["preference"] != float64(30) {
		t.Fatalf("role = %+v", role)
	}
}

func TestPlanOllamaRejectsInvalidTag(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(policyPath, ollamaPolicyFixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	if err := os.WriteFile(artifactPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 1)
	inventory := fakeOllamaInventory{models: map[string]OllamaModel{
		"UPPER": {Name: "UPPER", Digest: strings.Repeat("9", 64), Size: 1},
	}}
	if _, err := PlanOllama(context.Background(), policyPath, projection, OllamaOptions{
		ModelID: "UPPER", OutputDir: filepath.Join(dir, "plan"),
	}, inventory); err == nil {
		t.Fatal("an invalid uppercase tag was accepted")
	}
}

func TestPlanOllamaAgainstShippedPolicy(t *testing.T) {
	policyPath := filepath.Join("..", "..", "..", "resources", "ollama", "model-policy.json")
	original, err := os.ReadFile(policyPath)
	if err != nil {
		t.Skipf("shipped Ollama policy is unavailable: %v", err)
	}
	dir := t.TempDir()
	copied := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(copied, original, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	if err := os.WriteFile(artifactPath, []byte("variant"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("variant"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 7)
	projection.Role = "code.local"
	tag := "model-forge/policy-check"
	inventory := fakeOllamaInventory{models: map[string]OllamaModel{
		tag: {Name: tag, Digest: strings.Repeat("7", 64), Size: 4_000_000_000},
	}}
	plan, err := PlanOllama(context.Background(), copied, projection, OllamaOptions{
		ModelID: tag, OutputDir: filepath.Join(dir, "plan"), ObservedAt: "2026-12-04",
	}, inventory)
	if err != nil {
		t.Fatalf("PlanOllama against the shipped policy: %v", err)
	}
	body, _ := os.ReadFile(plan.CandidatePath)
	var candidate map[string]any
	if err := json.Unmarshal(body, &candidate); err != nil {
		t.Fatal(err)
	}
	var before map[string]any
	if err := json.Unmarshal(original, &before); err != nil {
		t.Fatal(err)
	}
	beforeModels := before["models"].(map[string]any)
	afterModels := candidate["models"].(map[string]any)
	if len(afterModels) != len(beforeModels)+1 {
		t.Fatalf("model count = %d, want %d", len(afterModels), len(beforeModels)+1)
	}
	beforeRoles := before["roles"].(map[string]any)
	afterRoles := candidate["roles"].(map[string]any)
	if len(afterRoles) != len(beforeRoles) {
		t.Fatalf("role count = %d, want %d", len(afterRoles), len(beforeRoles))
	}
	if _, ok := afterModels[tag]; !ok {
		t.Fatalf("candidate has no %q", tag)
	}
	for name, raw := range beforeModels {
		if name == tag {
			continue
		}
		beforeJSON, _ := json.Marshal(raw)
		afterJSON, _ := json.Marshal(afterModels[name])
		if string(beforeJSON) != string(afterJSON) {
			t.Fatalf("unrelated model %q changed", name)
		}
	}
}

func ollamaPolicyFixture() []byte {
	return []byte(`{
  "schema_version": "2026-06-10",
  "roles": {
    "code.local": {
      "model": "base:latest",
      "fallbacks": ["old:latest", "model-forge/variant-1"],
      "required_capabilities": ["generate", "chat"],
      "description": "local coding role",
      "preference": 20,
      "provenance": {"source_kind": "manual_policy", "confidence": "high", "source": "fixture", "observed_at": "2026-12-04"},
      "custom_role_field": "keep"
    }
  },
  "models": {
    "base:latest": {
      "family": "qwen",
      "tags": ["base"],
      "capabilities": ["generate", "chat"],
      "modalities": {"input": ["text"], "output": ["text"]},
      "context_window_tokens": 32768,
      "disk_size_gb_estimate": 4.0,
      "ram_gb_estimate": 8.0,
      "vram_gb_estimate": 8.0,
      "default_eligible": true,
      "use_case_notes": "base model",
      "caveats": ["base caveat"],
      "provenance": {
        "identity": {"source_kind": "manual_policy", "confidence": "high", "source": "fixture", "observed_at": "2026-12-04"}
      },
      "rights": {
        "artifact_id": "registry.ollama.ai/library/base:latest",
        "revision": "ollama-manifest:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
        "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
        "license_id": "Apache-2.0",
        "classification": "unrestricted",
        "lineage": [{"kind": "upstream_model", "identity": "Qwen/Base", "revision": "abc"}]
      },
      "custom_model_field": {"keep": true}
    }
  },
  "constraints": {
    "provenance_source_kinds": ["manual_policy", "ollama_tags"],
    "modality_vocabulary": ["text", "image"],
    "role_preference_order": ["code.local"]
  },
  "retention": {"pinned": [], "cold_after": "24h", "rationale": "fixture"},
  "residency": {"resident_roles": [], "idle_unload_seconds": 600, "rationale": "fixture"}
}
`)
}
