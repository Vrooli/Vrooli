package adapters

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

func testReadinessFiles(t *testing.T, ready bool) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	output := filepath.Join(dir, "lora-run.png")
	if err := os.WriteFile(output, []byte("png bytes from an attended gpu run"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := fileDigest(output)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(output)
	proof := ExecutionProof{
		Schema: ProofSchema, AdapterID: "model-forge-e2e-lora-2", Architecture: "sd15",
		Command: "make gpu-e2e-lora", Host: ProofHost{Platform: "linux/amd64", GPU: "RTX 4070 Ti SUPER", Driver: "580.178.04"},
		ExitCode: 0, OutputPath: output, OutputSHA256: digest, OutputBytes: info.Size(),
		GeneratedAt: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), Operator: "operator:matthew",
	}
	proofPath := filepath.Join(dir, "proof.json")
	proofBody, _ := json.MarshalIndent(proof, "", "  ")
	if err := os.WriteFile(proofPath, proofBody, 0o600); err != nil {
		t.Fatal(err)
	}
	seed := map[string]any{
		"schema_version": 1,
		"adapters": []any{
			map[string]any{"id": "model-forge-e2e-lora-2", "architecture": "sd15", "ready": ready, "enabled": true},
			map[string]any{"id": "model-forge-other-ready", "architecture": "sdxl", "ready": true, "enabled": true},
			map[string]any{"id": "other-pending", "architecture": "sdxl", "ready": false, "enabled": false},
		},
	}
	seedPath := filepath.Join(dir, "adapters.seed.json")
	seedBody, _ := json.MarshalIndent(seed, "", "  ")
	if err := os.WriteFile(seedPath, seedBody, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, proofPath, seedPath
}

func TestAttestAndVerifyReadiness(t *testing.T) {
	dir, proofPath, seedPath := testReadinessFiles(t, true)
	attestationPath := filepath.Join(dir, "readiness.attestation.json")
	attestation, err := AttestReadiness(proofPath, "operator:matthew", attestationPath, time.Now().UTC())
	if err != nil {
		t.Fatalf("AttestReadiness: %v", err)
	}
	if attestation.AdapterID != "model-forge-e2e-lora-2" || attestation.Decision != "ready" || !attestation.SeedReadyExpected {
		t.Fatalf("attestation = %+v", attestation)
	}
	check, err := VerifyReadiness(seedPath, "model-forge-e2e-lora-2", attestationPath, time.Now().UTC())
	if err != nil {
		t.Fatalf("VerifyReadiness: %v", err)
	}
	if !check.Ready || !check.ProofValid || !check.OutputValid || !check.SeedReady {
		t.Fatalf("check = %+v", check)
	}
}

func TestVerifyReadinessRefusesUnflippedSeed(t *testing.T) {
	dir, proofPath, seedPath := testReadinessFiles(t, false)
	attestationPath := filepath.Join(dir, "readiness.attestation.json")
	if _, err := AttestReadiness(proofPath, "operator:matthew", attestationPath, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	check, err := VerifyReadiness(seedPath, "model-forge-e2e-lora-2", attestationPath, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if check.Ready || check.SeedReady {
		t.Fatalf("unflipped seed was accepted: %+v", check)
	}
	if len(check.Errors) == 0 || !strings.Contains(check.Errors[0], "ready=false") {
		t.Fatalf("errors = %v", check.Errors)
	}
}

func TestLoadExecutionProofRejectsTamperedOutput(t *testing.T) {
	_, proofPath, _ := testReadinessFiles(t, true)
	if err := os.WriteFile(filepath.Join(filepath.Dir(proofPath), "lora-run.png"), []byte(strings.Repeat("x", 34)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadExecutionProof(proofPath); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("tampered output error = %v", err)
	}
}

func TestReadinessReportFindsReadyAdapterWithoutAttestation(t *testing.T) {
	dir, proofPath, seedPath := testReadinessFiles(t, true)
	attestationDir := filepath.Join(dir, "attestations")
	if err := os.MkdirAll(attestationDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := AttestReadiness(proofPath, "operator:matthew", filepath.Join(attestationDir, "model-forge.attestation.json"), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	report, err := ReadinessReport(seedPath, attestationDir, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := report["ok"].(bool); ok {
		t.Fatalf("report passed while other-ready has no attestation: %+v", report)
	}
	missing, _ := report["missing_attestation"].([]string)
	if len(missing) != 1 || missing[0] != "model-forge-other-ready" {
		t.Fatalf("missing = %v", report["missing_attestation"])
	}
	verified, _ := report["verified"].([]string)
	if len(verified) != 1 || verified[0] != "model-forge-e2e-lora-2" {
		t.Fatalf("verified = %v", report["verified"])
	}
}

func TestLoadExecutionProofAcceptsRealOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "generation.png")
	if err := os.WriteFile(output, []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("png-bytes"))
	proof := ExecutionProof{
		Schema: ProofSchema, AdapterID: "model-forge-test", Architecture: "sd15",
		Command: "image-tools generate --adapter model-forge-test", ExitCode: 0,
		OutputPath: output, OutputSHA256: hex.EncodeToString(digest[:]), OutputBytes: int64(len("png-bytes")),
		GeneratedAt: time.Now().UTC(), Operator: "agent:test",
	}
	path := filepath.Join(dir, "proof.json")
	body, err := json.MarshalIndent(proof, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, proofDigest, err := LoadExecutionProof(path)
	if err != nil {
		t.Fatalf("LoadExecutionProof: %v", err)
	}
	if loaded.AdapterID != "model-forge-test" || len(proofDigest) != 64 {
		t.Fatalf("loaded = %+v digest=%s", loaded, proofDigest)
	}
	// A changed output must invalidate the proof.
	if err := os.WriteFile(output, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadExecutionProof(path); err == nil {
		t.Fatal("tampered proof output was accepted")
	}
}

func TestLoadExecutionProofRejectsFailedRun(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "generation.png")
	if err := os.WriteFile(output, []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("png-bytes"))
	proof := ExecutionProof{
		Schema: ProofSchema, AdapterID: "model-forge-test", Architecture: "sd15",
		ExitCode: 1, OutputPath: output, OutputSHA256: hex.EncodeToString(digest[:]),
		OutputBytes: int64(len("png-bytes")), GeneratedAt: time.Now().UTC(), Operator: "agent:test",
	}
	path := filepath.Join(dir, "proof.json")
	body, _ := json.Marshal(proof)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadExecutionProof(path); err == nil {
		t.Fatal("failed attended run was accepted as readiness proof")
	}
}
