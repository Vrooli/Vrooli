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

func TestLoadBundleVerifiesManifestAndArtifact(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "adapter.safetensors")
	body := []byte("lora-weights")
	if err := os.WriteFile(artifact, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	bundle := validBundle(artifact, hex.EncodeToString(sum[:]), int64(len(body)))
	path := writeBundle(t, dir, bundle)
	loaded, digest, err := LoadBundle(path, time.Now().UTC())
	if err != nil {
		t.Fatalf("LoadBundle: %v", err)
	}
	if loaded.Adapter.ID != bundle.Adapter.ID || digest == "" {
		t.Fatalf("loaded = %+v digest=%s", loaded, digest)
	}

	receipt := BundleReceipt{
		Schema: BundleReceiptSchema, HandoffPath: path, HandoffSHA256: digest,
		AdapterID: loaded.Adapter.ID, Registered: true, JobID: "job-1",
		Ready: false, Attested: true, ImportedAt: time.Now().UTC(),
	}
	receiptPath := filepath.Join(dir, "import-receipt.json")
	if err := WriteReceipt(receiptPath, receipt); err != nil {
		t.Fatalf("WriteReceipt: %v", err)
	}
	raw, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), BundleReceiptSchema) || !strings.Contains(string(raw), `"ready": false`) {
		t.Fatalf("receipt = %s", raw)
	}
}

func TestLoadBundleRefusesDriftAndVaporware(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "adapter.safetensors")
	body := []byte("lora-weights")
	if err := os.WriteFile(artifact, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	good := validBundle(artifact, hex.EncodeToString(sum[:]), int64(len(body)))

	tampered := good
	tampered.Import.SHA256 = strings.Repeat("0", 64)
	if _, _, err := LoadBundle(writeBundle(t, t.TempDir(), tampered), time.Now()); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("tampered digest error = %v", err)
	}

	ready := good
	ready.Adapter.Ready = true
	if _, _, err := LoadBundle(writeBundle(t, t.TempDir(), ready), time.Now()); err == nil || !strings.Contains(err.Error(), "attended execution proof") {
		t.Fatalf("ready bundle error = %v", err)
	}

	arch := good
	arch.Adapter.Architecture = "not-a-real-arch"
	if _, _, err := LoadBundle(writeBundle(t, t.TempDir(), arch), time.Now()); err == nil {
		t.Fatal("unknown architecture was accepted")
	}

	rights := good
	rights.Rights.License = ""
	if _, _, err := LoadBundle(writeBundle(t, t.TempDir(), rights), time.Now()); err == nil {
		t.Fatal("bundle without rights was accepted")
	}

	wrongSchema := good
	wrongSchema.Schema = "other/v1"
	if _, _, err := LoadBundle(writeBundle(t, t.TempDir(), wrongSchema), time.Now()); err == nil {
		t.Fatal("unknown schema was accepted")
	}
}

func validBundle(artifact, digest string, bytes int64) Bundle {
	return Bundle{
		Schema: BundleSchema, VariantID: "variant-1", JobID: "job-1", PlanSHA256: strings.Repeat("a", 64),
		Artifact: BundleArtifact{ModelID: "model-1", Format: "safetensors"},
		Adapter: BundleAdapter{
			ID: "model-forge-variant-1", Name: "Model Forge variant-1", Kind: "lora",
			Architecture: "sd15", ScaleRange: BundleScale{Min: 0, Max: 2, Default: 1},
			Ready: false, Enabled: false,
		},
		Rights:    BundleRights{License: "Apache-2.0", Classification: "unrestricted"},
		Import:    BundleImport{Path: artifact, SHA256: digest, Bytes: bytes},
		CreatedAt: time.Now().UTC(),
	}
}

func writeBundle(t *testing.T, dir string, bundle Bundle) string {
	t.Helper()
	body, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, '\n')
	path := filepath.Join(dir, "image-adapter-handoff.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
