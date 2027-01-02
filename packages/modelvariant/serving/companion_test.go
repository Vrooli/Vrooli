package serving

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func accelerationManifestFixture() []byte {
	return []byte(`{
  "name": "ollama",
  "acceleration": {
    "claim": {
      "profile": {
        "steps": [
          {"label": "big:8b", "default_amount_bytes": 8589934592},
          {"label": "base:latest", "default_amount_bytes": 3221225472},
          {"label": "cpu", "default_amount_bytes": 0}
        ]
      }
    }
  }
}
`)
}

func TestOllamaAccelerationCompanionApplyRollback(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	originalPolicy := ollamaPolicyFixture()
	if err := os.WriteFile(policyPath, originalPolicy, 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "resource.json")
	originalManifest := accelerationManifestFixture()
	if err := os.WriteFile(manifestPath, originalManifest, 0o600); err != nil {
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
		ResourceManifestPath: manifestPath, SyncAcceleration: true, VRAMGB: 2, AccelerationAmountBytes: 2 << 30,
	}, inventory)
	if err != nil {
		t.Fatalf("PlanOllama: %v", err)
	}
	if len(plan.Companions) != 1 {
		t.Fatalf("companions = %+v", plan.Companions)
	}
	companion := plan.Companions[0]
	if companion.Kind != CompanionKindOllamaAcceleration || companion.Label != "model-forge/variant-1" {
		t.Fatalf("companion = %+v", companion)
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	verification, err := Verify(plan, now)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !verification.Ready || !verification.CompanionsReady || len(verification.Companions) != 1 {
		t.Fatalf("pre-apply verification = %+v", verification)
	}

	if _, err := Apply(plan, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	applied, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(applied) == string(originalManifest) {
		t.Fatal("acceleration manifest was not changed")
	}
	if !strings.Contains(string(applied), "model-forge/variant-1") {
		t.Fatalf("acceleration step was not added:\n%s", applied)
	}
	// The cpu fallback must stay last.
	var document map[string]any
	if err := json.Unmarshal(applied, &document); err != nil {
		t.Fatal(err)
	}
	steps := document["acceleration"].(map[string]any)["claim"].(map[string]any)["profile"].(map[string]any)["steps"].([]any)
	if label := steps[len(steps)-1].(map[string]any)["label"]; label != "cpu" {
		t.Fatalf("cpu step is no longer last: %v", steps)
	}
	verification, err = Verify(plan, now)
	if err != nil {
		t.Fatalf("Verify after apply: %v", err)
	}
	if !verification.CompanionsReady || !verification.Companions[0].MatchesCandidate || !verification.CandidateMatch {
		t.Fatalf("post-apply companion verification = %+v", verification)
	}
	againReceipt, err := applyCompanion(plan.Companions[0])
	if err != nil || againReceipt.Action != "unchanged" {
		t.Fatalf("idempotent companion apply = %+v, %v", againReceipt, err)
	}

	// Planning again while the applied state is in place must not propose a
	// duplicate step.
	again, err := PlanOllama(context.Background(), policyPath, projection, OllamaOptions{
		OutputDir: filepath.Join(dir, "plan2"), ObservedAt: "2026-12-04",
		ResourceManifestPath: manifestPath, SyncAcceleration: true, AccelerationAmountBytes: 2 << 30,
	}, inventory)
	if err != nil {
		t.Fatalf("second PlanOllama: %v", err)
	}
	if len(again.Companions) != 0 {
		t.Fatalf("second plan = %+v", again.Companions)
	}

	if _, err := Rollback(plan, now); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	restored, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != string(originalManifest) {
		t.Fatalf("acceleration manifest was not restored byte-for-byte:\n%s", restored)
	}
	restoredPolicy, _ := os.ReadFile(policyPath)
	if string(restoredPolicy) != string(originalPolicy) {
		t.Fatal("policy was not restored byte-for-byte")
	}
}

func TestOllamaAccelerationCompanionRefusesDrift(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	if err := os.WriteFile(policyPath, ollamaPolicyFixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "resource.json")
	if err := os.WriteFile(manifestPath, accelerationManifestFixture(), 0o600); err != nil {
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
		"model-forge/variant-1": {Name: "model-forge/variant-1", Digest: strings.Repeat("9", 64), Size: 1},
	}}
	plan, err := PlanOllama(context.Background(), policyPath, projection, OllamaOptions{
		OutputDir: filepath.Join(dir, "plan"), ObservedAt: "2026-12-04",
		ResourceManifestPath: manifestPath, SyncAcceleration: true, AccelerationAmountBytes: 2 << 30,
	}, inventory)
	if err != nil {
		t.Fatalf("PlanOllama: %v", err)
	}
	if err := os.WriteFile(manifestPath, []byte(`{"name":"ollama","acceleration":{"claim":{"profile":{"steps":[]}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(plan, time.Now().UTC()); err == nil || !strings.Contains(err.Error(), "changed since the plan") {
		t.Fatalf("Apply drift error = %v", err)
	}
	policy, _ := os.ReadFile(policyPath)
	if string(policy) != string(ollamaPolicyFixture()) {
		t.Fatal("policy was changed even though the companion drifted")
	}
}
