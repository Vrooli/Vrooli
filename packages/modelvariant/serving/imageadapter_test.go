package serving

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestPlanImageAdapterHandoff(t *testing.T) {
	dir := t.TempDir()
	artifactPath := filepath.Join(dir, "adapter.safetensors")
	body := []byte("safetensors-adapter")
	if err := os.WriteFile(artifactPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), int64(len(body)))
	projection.RuntimeTargets = []modelvariant.RuntimePin{{Name: "image-tools", Format: "safetensors", Serving: true}}
	projection.Artifact.Format = "safetensors"
	handoff, path, err := PlanImageAdapter(projection, ImageAdapterOptions{
		Architecture: "sd15", ID: "model-forge-lora-1", Name: "Character LoRA",
		OutputDir: filepath.Join(dir, "handoff"),
		Now:       func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("PlanImageAdapter: %v", err)
	}
	if handoff.Adapter.Kind != "lora" || handoff.Adapter.Architecture != "sd15" || handoff.Adapter.Ready {
		t.Fatalf("adapter = %+v", handoff.Adapter)
	}
	if handoff.Adapter.ScaleRange.Default != 1 || handoff.Adapter.ScaleRange.Max != 2 {
		t.Fatalf("scale = %+v", handoff.Adapter.ScaleRange)
	}
	if !strings.Contains(strings.Join(handoff.Import.Command, " "), "adapters import") {
		t.Fatalf("command = %+v", handoff.Import.Command)
	}
	if handoff.Import.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("import = %+v", handoff.Import)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("handoff file: %v", err)
	}
}

func TestPlanImageAdapterRequiresImageToolsTarget(t *testing.T) {
	dir := t.TempDir()
	artifactPath := filepath.Join(dir, "adapter.safetensors")
	if err := os.WriteFile(artifactPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 1)
	projection.Artifact.Format = "safetensors"
	if _, _, err := PlanImageAdapter(projection, ImageAdapterOptions{Architecture: "sd15", OutputDir: dir}); err == nil || !strings.Contains(err.Error(), "image-tools") {
		t.Fatalf("error = %v, want image-tools target refusal", err)
	}
}

func TestPlanImageAdapterRejectsUnsupportedArchitecture(t *testing.T) {
	dir := t.TempDir()
	artifactPath := filepath.Join(dir, "adapter.safetensors")
	if err := os.WriteFile(artifactPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 1)
	projection.Artifact.Format = "safetensors"
	if _, _, err := PlanImageAdapter(projection, ImageAdapterOptions{Architecture: "made-up", OutputDir: dir}); err == nil {
		t.Fatal("unsupported architecture was accepted")
	}
}

func TestPlanImageAdapterRejectsTamperedFile(t *testing.T) {
	dir := t.TempDir()
	artifactPath := filepath.Join(dir, "adapter.safetensors")
	if err := os.WriteFile(artifactPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	projection := testProjection(artifactPath, strings.Repeat("a", 64), 1)
	projection.RuntimeTargets = []modelvariant.RuntimePin{{Name: "image-tools", Format: "safetensors", Serving: true}}
	projection.Artifact.Format = "safetensors"
	if _, _, err := PlanImageAdapter(projection, ImageAdapterOptions{Architecture: "sdxl", OutputDir: dir}); err == nil {
		t.Fatal("tampered adapter digest was accepted")
	}
}

func TestPlanImageAdapterRequiresSafetensors(t *testing.T) {
	dir := t.TempDir()
	artifactPath := filepath.Join(dir, "adapter.gguf")
	if err := os.WriteFile(artifactPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("x"))
	projection := testProjection(artifactPath, hex.EncodeToString(sum[:]), 1)
	projection.RuntimeTargets = []modelvariant.RuntimePin{{Name: "image-tools", Format: "safetensors", Serving: true}}
	projection.Artifact.Format = "gguf"
	projection.Artifact.Files = []modelvariant.FilePin{{Path: artifactPath, SHA256: hex.EncodeToString(sum[:]), Bytes: 1}}
	if _, _, err := PlanImageAdapter(projection, ImageAdapterOptions{Architecture: "sd15", OutputDir: dir}); err == nil {
		t.Fatal("non-safetensors adapter was accepted")
	}
}
