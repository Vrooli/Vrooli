package models

import (
	"context"
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func quantizedRecipe(t *testing.T) recipe {
	t.Helper()
	var entry recipe
	require.NoError(t, json.Unmarshal([]byte(`{
		"id":"qlora-sft","engine":"peft-sft","kind":"qlora_sft",
		"parameters":{"epochs":2,"quantization_bits":4},
		"requirements":{"min_vram_gb":8,"min_ram_gb":16,"min_disk_gb":1,"platforms":["linux/amd64"]},
		"evaluation":{"primary_metric":"pass_rate","min_delta":0.01,"guardrails":{"refusal_rate":0.01}}
	}`), &entry))
	return entry
}

func TestQuantizedRecipeGates(t *testing.T) {
	entry := quantizedRecipe(t)
	require.True(t, entry.compatible(entry.ID))
	book := map[string]recipe{entry.ID: entry}
	require.Equal(t, false, recipeChoices(book, false)[1]["available"])
	require.Equal(t, true, recipeChoices(book, true)[1]["available"])
	host := hostReport{Platform: "linux/amd64", RAM: 16, Disk: 1, VRAM: 8}
	require.True(t, host.supports(entry))
	host.VRAM = 7.99
	require.False(t, host.supports(entry))
	entry.Parameters.Bits = 8
	require.False(t, entry.compatible(entry.ID), "reject unreviewed overrides")
	entry.Parameters.Bits = 4
	entry.Kind = "lora_sft"
	require.False(t, entry.compatible(entry.ID), "reject mismatched recipe kind")
	entry.ID = "lora-sft"
	require.False(t, entry.compatible(entry.ID), "never run a quantized recipe as LoRA")
	entry.Parameters.Bits = 0
	require.True(t, entry.compatible(entry.ID))
	require.False(t, entry.compatible("new-training-method"))
}

func TestQLoRAAvailabilityRequiresManagedTrainerAndBackend(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_ROOT", root)
	bin := filepath.Join(root, "toolchain", "venv", "bin")
	require.NoError(t, os.MkdirAll(bin, 0700))
	trainer := filepath.Join(bin, "peft-trainer")
	qualification := object{"recipe_id": "qlora-sft", "kind": "qlora_sft", "engine": "peft-sft", "ready": true, "gpu_detected": true, "tools": []object{{"executable": trainer, "found": true}}}
	run := func(_ context.Context, args ...string) ([]byte, error) {
		require.Equal(t, []string{"engines", "qualify", "--recipe", "qlora-sft", "--json"}, args)
		return json.Marshal(qualification)
	}
	require.False(t, quantizationReady(t.Context(), run), "cannot trust a stale tool receipt")
	require.NoError(t, os.WriteFile(trainer, []byte("#!/bin/sh\necho 'qlora_sft --quantization-bits'\n"), 0700))
	require.False(t, quantizationReady(t.Context(), run), "trainer alone cannot qualify NF4")
	python := filepath.Join(bin, "python")
	require.NoError(t, os.WriteFile(python, []byte("#!/bin/sh\nexit 1\n"), 0700))
	require.False(t, quantizationReady(t.Context(), run), "missing native kernel")
	require.NoError(t, os.WriteFile(python, []byte("#!/bin/sh\n[ \"$1 $2 $3\" = '-E -P -c' ]\n"), 0700))
	require.True(t, quantizationReady(t.Context(), run))
	qualification["gpu_detected"] = false
	require.False(t, quantizationReady(t.Context(), run))
	qualification["gpu_detected"] = true
	qualification["tools"] = []object{{"executable": python, "found": true}}
	require.False(t, quantizationReady(t.Context(), run), "reject an unrelated engine path")
}

func TestQuantizedPreparationNeverFallsBack(t *testing.T) {
	entry := quantizedRecipe(t)
	run := func(_ context.Context, args ...string) ([]byte, error) {
		switch args[0] {
		case "recipes":
			return json.Marshal(object{"recipes": map[string]recipe{entry.ID: entry}})
		case "engines":
			return []byte(`{"ready":false}`), nil
		}
		t.Fatal("unavailable method reached planning")
		return nil, nil
	}
	_, err := planTraining(t.Context(), run, "unused", writingBase{}, t.TempDir(), entry.ID)
	require.EqualError(t, err, quantizationIssue)
}

func TestEvaluationReservesUnquantizedBase(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_ROOT", root)
	dir := filepath.Join(root, "work", "prose-studio", "garden")
	require.NoError(t, os.MkdirAll(dir, 0700))
	path := filepath.Join(dir, "pinned.json")
	digest := strings.Repeat("c", 64)
	plan := object{"job_id": "garden", "plan_sha256": digest, "role": "prose.private.garden", "recipe": object{"id": "qlora-sft"},
		"capacity": peaks{RAM: 16 << 30, VRAM: 9 << 30},
		"base":     object{"files": []object{{"path": "first.safetensors", "bytes": 2 << 30}, {"path": "config.json", "bytes": 64}, {"path": "second.safetensors", "bytes": 1 << 30}}}}
	write := func() { require.NoError(t, os.WriteFile(path, []byte(encode(plan)), 0600)) }
	write()
	before, err := loadEvaluationPlan("garden", path)
	require.NoError(t, err)
	require.Equal(t, peaks{RAM: 19 << 30, VRAM: 12 << 30}, before.Capacity)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tokenization.json"), []byte("{}"), 0600))
	w := httptest.NewRecorder()
	run := func(context.Context, ...string) ([]byte, error) { return []byte("{}"), nil }
	require.True(t, addPlanDetails(w, t.Context(), run, "garden", []byte(encode(object{"plan_sha256": digest}))))
	require.Contains(t, w.Body.String(), `"vram_peak_bytes":12884901888`)
	store := trainingStore{forge: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "jobs" {
			return []byte(`{"job_id":"garden"}`), nil
		}
		return []byte(`{"ready":false}`), nil
	}}
	require.EqualError(t, store.checkCapacity(t.Context(), submission{JobID: "garden", PlanSHA256: digest, Estimate: "5m"}, path), quantizationIssue, "a missing backend must stop submission even after successful preparation")
	for _, size := range []int64{0, -1, math.MaxInt64} {
		plan["base"] = object{"files": []object{{"path": "first.safetensors", "bytes": size}}}
		write()
		_, err = loadEvaluationPlan("garden", path)
		require.Error(t, err)
	}
	delete(plan, "base")
	write()
	_, err = loadEvaluationPlan("garden", path)
	require.Error(t, err)
	plan["recipe"] = object{"id": "lora-sft"}
	write()
	plain, err := loadEvaluationPlan("garden", path)
	require.NoError(t, err)
	require.Equal(t, peaks{RAM: 16 << 30, VRAM: 9 << 30}, plain.Capacity)
}
