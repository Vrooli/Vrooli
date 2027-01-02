package forge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/serving"
)

func TestAdapterLifecycleCLI(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	seedQualifiedJob(t, deps, dir, root, "job-adapt", "arm-adapt", strings.Repeat("5", 64), 0.80)
	if err := runVariantsPromote(deps, []string{"--job", "job-adapt"}); err != nil {
		t.Fatalf("variants promote: %v\nstderr: %s", err, errOut.String())
	}

	out.Reset()
	if err := runAdaptersList(deps, []string{"--json"}); err != nil {
		t.Fatalf("adapters list: %v", err)
	}
	var items []adaptercatalog.Adapter
	if err := json.Unmarshal(out.Bytes(), &items); err != nil {
		t.Fatalf("decode adapters: %v\n%s", err, out.String())
	}
	if len(items) != 1 || items[0].ID != "job-adapt" || !items[0].Ready {
		t.Fatalf("adapters = %+v", items)
	}
	if items[0].Kind != adaptercatalog.KindLoRA || len(items[0].TargetModules) == 0 {
		t.Fatalf("adapter = %+v", items[0])
	}

	out.Reset()
	if err := runAdaptersCheck(deps, []string{"--id", "job-adapt", "--target", "ollama", "--json"}); err != nil {
		t.Fatalf("adapters check ollama: %v", err)
	}
	var check struct {
		Support adaptercatalog.Support `json:"support"`
	}
	if err := json.Unmarshal(out.Bytes(), &check); err != nil {
		t.Fatal(err)
	}
	if check.Support.Mode != adaptercatalog.ModeDerivedModel {
		t.Fatalf("support = %+v", check.Support)
	}
	if err := runAdaptersCheck(deps, []string{"--id", "job-adapt", "--target", "llama-cpp"}); err == nil || !strings.Contains(err.Error(), "merge_required") {
		t.Fatalf("llama.cpp check error = %v, want merge_required", err)
	}

	out.Reset()
	recipeDir := filepath.Join(dir, "adapter-recipe")
	if err := runAdaptersMaterialize(deps, []string{
		"--id", "job-adapt", "--target", "ollama", "--base-model", "qwen3:1.7b",
		"--model-id", "model-forge/job-adapt", "--out", recipeDir, "--json",
	}); err != nil {
		t.Fatalf("adapters materialize: %v", err)
	}
	var response struct {
		Recipe serving.AdapterRecipe `json:"recipe"`
		Path   string                `json:"path"`
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Recipe.Mode != adaptercatalog.ModeDerivedModel || !strings.Contains(strings.Join(response.Recipe.Command, " "), "ollama create") {
		t.Fatalf("recipe = %+v", response.Recipe)
	}
	if _, err := os.Stat(filepath.Join(recipeDir, "Modelfile")); err != nil {
		t.Fatalf("Modelfile: %v", err)
	}

	if err := runVariantsServePlan(deps, []string{
		"--role", "code.local", "--target", "ollama", "--policy", filepath.Join(dir, "policy.json"),
		"--out", filepath.Join(dir, "serve"),
	}); err == nil || !strings.Contains(err.Error(), "adapter, not a servable model") {
		t.Fatalf("serve-plan error = %v, want adapter refusal", err)
	}
}

func TestAdaptersRegisterRefusesUnqualifiedJob(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	input := testPlanInput(t, dir)
	input.JobID = "job-unqualified"
	input.Output.Path = filepath.Join(dir, "out", "job-unqualified.safetensors")
	inputPath := filepath.Join(dir, "job-unqualified-input.json")
	planPath := filepath.Join(dir, "job-unqualified-plan.json")
	writeTestJSON(t, inputPath, input)
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath, "--skip-file-verification"}); err != nil {
		t.Fatal(err)
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatal(err)
	}
	if err := runAdaptersRegister(deps, []string{"--job", "job-unqualified"}); err == nil || !strings.Contains(err.Error(), "requires qualified") {
		t.Fatalf("error = %v, want qualification refusal", err)
	}
}
