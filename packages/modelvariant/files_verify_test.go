package modelvariant

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerifyDatasetFiles(t *testing.T) {
	dir := t.TempDir()
	rightsBody := []byte(`{"license":"Apache-2.0"}`)
	rightsPath := filepath.Join(dir, "rights.json")
	if err := os.WriteFile(rightsPath, rightsBody, 0o600); err != nil {
		t.Fatal(err)
	}
	rightsSum := sha256.Sum256(rightsBody)
	rights := RightsPin{
		Ref: rightsPath, SHA256: hex.EncodeToString(rightsSum[:]),
		License: "Apache-2.0", Classification: "unrestricted",
		Uses: []RightsUse{UseLocalInference},
	}
	trainBody := []byte("{\"text\":\"row\"}\n")
	trainPath := filepath.Join(dir, "train.jsonl")
	if err := os.WriteFile(trainPath, trainBody, 0o600); err != nil {
		t.Fatal(err)
	}
	trainSum := sha256.Sum256(trainBody)
	manifest := DatasetManifest{
		Schema: DatasetSchema, ID: "verify-dataset", Revision: strings.Repeat("a", 40),
		CreatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		Source:    "operator traces", License: "Apache-2.0", Rights: rights,
		Splits: map[string]Split{
			"train": {Files: []FilePin{{Path: trainPath, SHA256: hex.EncodeToString(trainSum[:]), Bytes: int64(len(trainBody))}}},
		},
		Scrub:      ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "operator"},
		Provenance: Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	if err := VerifyDatasetFiles(manifest, true); err != nil {
		t.Fatalf("VerifyDatasetFiles: %v", err)
	}

	if err := os.WriteFile(trainPath, bytes.Repeat([]byte("x"), len(trainBody)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDatasetFiles(manifest, true); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("error = %v, want digest mismatch", err)
	}
	if err := VerifyDatasetFiles(manifest, false); err != nil {
		t.Fatalf("fast verify should accept same-size bytes: %v", err)
	}

	if err := os.Remove(rightsPath); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDatasetFiles(manifest, false); err == nil || !strings.Contains(err.Error(), "rights receipt") {
		t.Fatalf("error = %v, want missing rights receipt", err)
	}
}
