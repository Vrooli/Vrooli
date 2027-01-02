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
)

func TestPlanGatewayCandidateApplyRollback(t *testing.T) {
	dir := t.TempDir()
	catalogPath := filepath.Join(dir, "inference-role-catalog.json")
	original := []byte(`{
  "schema_version": 1,
  "roles": {
    "chat.default": {
      "description": "default chat",
      "timeout_ms": 60000,
      "candidates": [
        {"provider": "ollama", "resource_role": "chat.default", "reason": "primary"}
      ]
    }
  }
}
`)
	if err := os.WriteFile(catalogPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	resourcePolicyPath := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(resourcePolicyPath, ollamaPolicyFixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	body := []byte("variant")
	if err := os.WriteFile(artifactPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), int64(len(body)))
	projection.Role = "code.local"
	plan, err := PlanGateway(catalogPath, projection, GatewayOptions{
		Role: "chat.default", Provider: "ollama", ResourceRole: "code.local",
		ResourcePolicyPath: resourcePolicyPath,
		OutputDir:          filepath.Join(dir, "plan"),
		Now:                func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("PlanGateway: %v", err)
	}
	if plan.Target != TargetAIGateway || plan.ResourceModel != "base:latest" {
		t.Fatalf("plan = %+v", plan)
	}
	bodyBytes, _ := os.ReadFile(plan.CandidatePath)
	var candidate map[string]any
	if err := json.Unmarshal(bodyBytes, &candidate); err != nil {
		t.Fatal(err)
	}
	candidates := candidate["roles"].(map[string]any)["chat.default"].(map[string]any)["candidates"].([]any)
	if len(candidates) != 2 {
		t.Fatalf("candidates = %+v", candidates)
	}
	second := candidates[1].(map[string]any)
	if second["provider"] != "ollama" || second["resource_role"] != "code.local" {
		t.Fatalf("new candidate = %+v", second)
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if _, err := Apply(plan, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := Rollback(plan, now); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	restored, _ := os.ReadFile(catalogPath)
	if string(restored) != string(original) {
		t.Fatal("gateway catalog was not restored byte-for-byte")
	}
}

func TestPlanGatewayRefusesDuplicateCandidate(t *testing.T) {
	dir := t.TempDir()
	catalogPath := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(catalogPath, []byte(`{"schema_version":1,"roles":{"chat.default":{"candidates":[{"provider":"ollama","resource_role":"chat.default","reason":"primary"}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	if err := os.WriteFile(artifactPath, []byte("variant"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("variant"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 7)
	if _, err := PlanGateway(catalogPath, projection, GatewayOptions{
		Role: "chat.default", Provider: "ollama", ResourceRole: "chat.default",
		OutputDir: filepath.Join(dir, "plan"),
	}); err == nil || !strings.Contains(err.Error(), "already has candidate") {
		t.Fatalf("error = %v, want duplicate refusal", err)
	}
}

func TestPlanGatewayRejectsUnknownResourceRole(t *testing.T) {
	dir := t.TempDir()
	catalogPath := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(catalogPath, []byte(`{"schema_version":1,"roles":{"chat.default":{"candidates":[]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	resourcePolicyPath := filepath.Join(dir, "policy.json")
	if err := os.WriteFile(resourcePolicyPath, ollamaPolicyFixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	if err := os.WriteFile(artifactPath, []byte("variant"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("variant"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 7)
	if _, err := PlanGateway(catalogPath, projection, GatewayOptions{
		Role: "chat.default", Provider: "ollama", ResourceRole: "missing.role",
		ResourcePolicyPath: resourcePolicyPath, OutputDir: filepath.Join(dir, "plan"),
	}); err == nil || !strings.Contains(err.Error(), "has no role") {
		t.Fatalf("error = %v, want resource-role refusal", err)
	}
}

func TestPlanGatewayInsertsAtPosition(t *testing.T) {
	dir := t.TempDir()
	catalogPath := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(catalogPath, []byte(`{"schema_version":1,"roles":{"chat.default":{"candidates":[{"provider":"ollama","resource_role":"chat.default","reason":"primary"}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(dir, "variant.safetensors")
	if err := os.WriteFile(artifactPath, []byte("variant"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("variant"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 7)
	plan, err := PlanGateway(catalogPath, projection, GatewayOptions{
		Role: "chat.default", Provider: "ollama", ResourceRole: "code.local",
		Position: intPointer(0), OutputDir: filepath.Join(dir, "plan"),
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(plan.CandidatePath)
	var candidate map[string]any
	if err := json.Unmarshal(body, &candidate); err != nil {
		t.Fatal(err)
	}
	candidates := candidate["roles"].(map[string]any)["chat.default"].(map[string]any)["candidates"].([]any)
	if candidates[0].(map[string]any)["resource_role"] != "code.local" {
		t.Fatalf("candidate was not inserted first: %+v", candidates)
	}
}

func intPointer(value int) *int { return &value }
