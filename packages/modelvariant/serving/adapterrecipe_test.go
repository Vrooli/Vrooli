package serving

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
)

func TestPlanAdapterRecipeOllama(t *testing.T) {
	dir := t.TempDir()
	adapter := testAdapter(t, dir, "safetensors")
	recipe, path, err := PlanAdapterRecipe(adapter, AdapterRecipeOptions{
		Target: adaptercatalog.TargetOllama, BaseModel: "qwen3:1.7b",
		ModelID: "model-forge/adapter-1", OutputDir: filepath.Join(dir, "recipe"),
		Now: func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("PlanAdapterRecipe: %v", err)
	}
	if recipe.Mode != adaptercatalog.ModeDerivedModel {
		t.Fatalf("mode = %s", recipe.Mode)
	}
	if !strings.Contains(strings.Join(recipe.Command, " "), "ollama create model-forge/adapter-1") {
		t.Fatalf("command = %+v", recipe.Command)
	}
	if len(recipe.Files) != 1 || recipe.Files[0].Kind != "ollama-modelfile" {
		t.Fatalf("files = %+v", recipe.Files)
	}
	body, err := os.ReadFile(recipe.Files[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "FROM qwen3:1.7b") || !strings.Contains(string(body), "ADAPTER "+adapter.Artifact.Files[0].Path) {
		t.Fatalf("Modelfile = %s", body)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("recipe file: %v", err)
	}
}

func TestPlanAdapterRecipeLlamaCPPGGUF(t *testing.T) {
	dir := t.TempDir()
	adapter := testAdapter(t, dir, "gguf")
	base := filepath.Join(dir, "base.gguf")
	if err := os.WriteFile(base, []byte("base"), 0o600); err != nil {
		t.Fatal(err)
	}
	recipe, _, err := PlanAdapterRecipe(adapter, AdapterRecipeOptions{
		Target: adaptercatalog.TargetLlamaCPP, BaseModel: base, ModelID: "adapter-1",
		OutputDir: filepath.Join(dir, "recipe"),
	})
	if err != nil {
		t.Fatalf("PlanAdapterRecipe: %v", err)
	}
	if recipe.Mode != adaptercatalog.ModeHotLoad {
		t.Fatalf("mode = %s", recipe.Mode)
	}
	command := strings.Join(recipe.Command, " ")
	if !strings.Contains(command, "--lora") || !strings.Contains(command, adapter.Artifact.Files[0].Path) {
		t.Fatalf("command = %s", command)
	}
}

func TestPlanAdapterRecipeRefusesSafetensorsOnLlamaCPP(t *testing.T) {
	dir := t.TempDir()
	adapter := testAdapter(t, dir, "safetensors")
	base := filepath.Join(dir, "base.gguf")
	if err := os.WriteFile(base, []byte("base"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := PlanAdapterRecipe(adapter, AdapterRecipeOptions{
		Target: adaptercatalog.TargetLlamaCPP, BaseModel: base, OutputDir: filepath.Join(dir, "recipe"),
	})
	if err == nil || !strings.Contains(err.Error(), "converted or merged") {
		t.Fatalf("error = %v, want merge guidance", err)
	}
}

func TestPlanAdapterRecipeRefusesTamperedArtifact(t *testing.T) {
	dir := t.TempDir()
	adapter := testAdapter(t, dir, "safetensors")
	tampered := bytes.Repeat([]byte("x"), int(adapter.Artifact.Files[0].Bytes))
	if err := os.WriteFile(adapter.Artifact.Files[0].Path, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := PlanAdapterRecipe(adapter, AdapterRecipeOptions{
		Target: adaptercatalog.TargetOllama, BaseModel: "qwen3:1.7b", OutputDir: filepath.Join(dir, "recipe"),
	})
	if err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("error = %v, want digest refusal", err)
	}
}

func TestModelPlansRefuseAdapterProjection(t *testing.T) {
	dir := t.TempDir()
	adapter := testAdapter(t, dir, "safetensors")
	projection := testProjection(adapter.Artifact.Files[0].Path, adapter.Artifact.Files[0].SHA256, adapter.Artifact.Files[0].Bytes)
	projection.ArtifactKind = "adapter"
	projection.Artifact = adapter.Artifact
	if err := ValidateProjection(projection); err != nil {
		t.Fatalf("ValidateProjection: %v", err)
	}
	if _, err := PlanLlamaCPP(filepath.Join(dir, "policy.json"), projection, LlamaOptions{OutputDir: dir}); err == nil || !strings.Contains(err.Error(), "adapter, not a servable model") {
		t.Fatalf("llama.cpp error = %v", err)
	}
	if _, err := PlanOllama(context.Background(), filepath.Join(dir, "policy.json"), projection, OllamaOptions{OutputDir: dir}, nil); err == nil || !strings.Contains(err.Error(), "adapter, not a servable model") {
		t.Fatalf("ollama error = %v", err)
	}
	if _, err := PlanGateway(filepath.Join(dir, "catalog.json"), projection, GatewayOptions{Role: "chat.default", Provider: "ollama", ResourceRole: "code.local", OutputDir: dir}); err == nil || !strings.Contains(err.Error(), "adapter, not a servable model") {
		t.Fatalf("gateway error = %v", err)
	}
}

func testAdapter(t *testing.T, dir, format string) adaptercatalog.Adapter {
	t.Helper()
	path := filepath.Join(dir, "adapter."+format)
	body := []byte("adapter-" + format)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	rights := modelvariant.RightsPin{
		Ref: filepath.Join(dir, "rights.json"), SHA256: strings.Repeat("a", 64),
		License: "Apache-2.0", Classification: "unrestricted",
		Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
	}
	return adaptercatalog.Adapter{
		Schema: adaptercatalog.Schema, ID: "adapter-1", Name: "Adapter 1",
		Kind: adaptercatalog.KindLoRA, BaseModelID: "Qwen/Qwen3-1.7B", BaseDigest: strings.Repeat("1", 64),
		TargetModules: []string{"q_proj", "v_proj"}, Rank: 8, Alpha: 16, Format: format,
		Serving: adaptercatalog.ServingMatrix(adaptercatalog.KindLoRA, format),
		Artifact: modelvariant.ArtifactPin{
			ModelID: "adapter-1", Source: "model-forge://exp/arm", Revision: strings.Repeat("2", 40), Format: format,
			Files:  []modelvariant.FilePin{{Path: path, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}},
			Rights: rights,
		},
		Rights: rights, JobID: "job-1", VariantID: "variant-1", Ready: true,
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
		CreatedAt:  time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
	}
}

func TestModelPlansRefuseImageAdapterProjection(t *testing.T) {
	dir := t.TempDir()
	adapter := testAdapter(t, dir, "safetensors")
	projection := testProjection(adapter.Artifact.Files[0].Path, adapter.Artifact.Files[0].SHA256, adapter.Artifact.Files[0].Bytes)
	projection.ArtifactKind = "adapter"
	projection.Artifact = adapter.Artifact
	projection.RuntimeTargets = []modelvariant.RuntimePin{{Name: "image-tools", Format: "safetensors", Serving: true}}
	if _, err := PlanLlamaCPP(filepath.Join(dir, "policy.json"), projection, LlamaOptions{OutputDir: dir}); err == nil || !strings.Contains(err.Error(), "image adapter") {
		t.Fatalf("error = %v, want image adapter refusal", err)
	}
}
