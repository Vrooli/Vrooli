package serving

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVerifyDetectsDriftBeforeApply(t *testing.T) {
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
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	verification, err := Verify(plan, now)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !verification.Ready || !verification.PolicyMatches || !verification.CandidateValid || !verification.ArtifactMatches || !verification.RollbackReady {
		t.Fatalf("verification = %+v", verification)
	}
	if verification.BackupPresent {
		t.Fatal("pre-apply verification should not require a backup")
	}

	if err := os.WriteFile(policyPath, []byte(`{"schema_version":1,"roles":{},"models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	verification, err = Verify(plan, now)
	if err != nil {
		t.Fatalf("Verify after drift: %v", err)
	}
	if verification.Ready || verification.PolicyMatches || verification.RollbackReady {
		t.Fatalf("drift was not detected: %+v", verification)
	}
	if len(verification.Warnings) == 0 {
		t.Fatal("drift produced no warning")
	}

	if err := os.WriteFile(plan.CandidatePath, []byte(`{"roles":{},"models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	verification, err = Verify(plan, now)
	if err != nil {
		t.Fatal(err)
	}
	if verification.CandidateMatch || verification.Ready {
		t.Fatalf("candidate drift was not detected: %+v", verification)
	}
}
