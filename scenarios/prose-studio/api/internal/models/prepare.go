package models

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type writingBase struct {
	ID    string `json:"id"`
	Model string `json:"model"`
	pin   map[string]any
}

// Only reviewed, locally acquired text checkpoints can become training bases.
// Forge rehashes all files against the acquisition receipt before creating a job.
func writingBases() []writingBase {
	bases := []writingBase{}
	if !filepath.IsAbs(forgeRoot()) {
		return bases
	}
	root := filepath.Join(forgeRoot(), "models")
	dirs, _ := os.ReadDir(root)
	for _, dir := range dirs {
		if !dir.IsDir() || !resourceID.MatchString(dir.Name()) {
			continue
		}
		base, err := loadBase(filepath.Join(root, dir.Name()))
		if err == nil {
			bases = append(bases, base)
		}
	}
	return bases
}

func loadBase(dir string) (writingBase, error) {
	var receipt struct {
		Repo     string
		Revision string `json:"resolved_revision"`
		Files    []struct {
			Path   string
			SHA256 string
			Bytes  int64
		}
	}
	var rights struct{ License, Classification, Reviewed string }
	var config struct{ Architectures []string }
	invalid := errors.New("missing reviewed local causal language model")
	read := func(name string, target any) []byte {
		path, ok := safeManifestPath(filepath.Join(dir, name), dir)
		if !ok {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, target) != nil {
			return nil
		}
		return data
	}
	if read("acquisition-receipt.json", &receipt) == nil || read("config.json", &config) == nil || len(config.Architectures) == 0 || !strings.HasSuffix(config.Architectures[0], "ForCausalLM") {
		return writingBase{}, invalid
	}
	data := read("rights.json", &rights)
	if data == nil || rights.Classification != "unrestricted" || rights.Reviewed == "" || rights.License == "" {
		return writingBase{}, invalid
	}
	rp := map[string]any{"ref": filepath.Join(dir, "rights.json"), "sha256": fmt.Sprintf("%x", sha256.Sum256(data)), "license": rights.License, "classification": rights.Classification, "uses": []string{"model_training", "local_inference"}}
	files := []map[string]any{}
	hasWeights := false
	for _, f := range receipt.Files {
		path, ok := safeManifestPath(f.Path, dir)
		if !ok || path != f.Path {
			return writingBase{}, invalid
		}
		hasWeights = hasWeights || strings.HasSuffix(path, ".safetensors")
		files = append(files, map[string]any{"path": path, "sha256": f.SHA256, "bytes": f.Bytes})
	}
	if !hasWeights {
		return writingBase{}, invalid
	}
	return writingBase{filepath.Base(dir), receipt.Repo, map[string]any{"model_id": receipt.Repo, "revision": receipt.Revision, "source": "file://" + dir, "format": "safetensors", "files": files, "rights": rp}}, nil
}

type trainingInput struct {
	File string `json:"file"`
	Base string `json:"base"`
}

func prepareTraining(run commandRunner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in trainingInput
		if !decodeBody(w, r, &in) {
			return
		}
		file, ok := safeManifestPath(in.File, forgeDataRoot())
		if !ok || filepath.Base(file) != "dataset.json" || filepath.Base(filepath.Dir(file)) != "dataset" || !strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(file))), "prose-") {
			writeError(w, 400, "Select a reviewed Prose Studio corpus")
			return
		}
		for _, base := range writingBases() {
			if base.ID != in.Base {
				continue
			}
			result, err := createTrainingJob(r.Context(), run, file, base)
			if err != nil {
				writeError(w, 422, err.Error())
				return
			}
			writeJSON(w, 201, result)
			return
		}
		writeError(w, 400, "Select an available local base model")
	}
}

func createTrainingJob(ctx context.Context, run commandRunner, file string, base writingBase) (map[string]any, error) {
	if _, err := run(ctx, "datasets", "verify", "--file", file, "--json"); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Rights struct {
			Ref    string
			SHA256 string
			Uses   []string
		}
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return nil, errors.New("invalid dataset manifest")
	}
	corpus := filepath.Dir(filepath.Dir(file))
	receipt, ok := safeManifestPath(filepath.Join(corpus, "permission.json"), corpus)
	data, err := os.ReadFile(receipt)
	var consent struct{ Confirmed bool }
	if !ok || err != nil || json.Unmarshal(data, &consent) != nil || !consent.Confirmed || !slices.Contains(manifest.Rights.Uses, "model_training") || manifest.Rights.Ref != receipt || manifest.Rights.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return nil, errors.New("dataset does not match its training permission")
	}
	root := filepath.Join(forgeRoot(), "work", "prose-studio")
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, "voice-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	path := func(name string) string { return filepath.Join(dir, name) }
	id := filepath.Base(dir)
	suite, err := run(ctx, "evaluation", "suite", "from-dataset", "--dataset", file, "--split", "heldout", "--input-field", "text", "--grader", "slop", "--system-prompt", "Rewrite the passage in a natural voice. Preserve all facts. Return only the rewritten passage.", "--out", path("suite.json"), "--json")
	if err != nil {
		return nil, err
	}
	var generated struct{ Suite map[string]any }
	if err = json.Unmarshal(suite, &generated); err != nil {
		return nil, err
	}
	digest, err := run(ctx, "evaluation", "suite", "digest", "--file", path("suite.json"), "--json")
	if err != nil {
		return nil, err
	}
	var cases map[string]any
	if err = json.Unmarshal(digest, &cases); err != nil {
		return nil, err
	}
	candidate := []byte(`{"license":"Private local use under the base model and writing sample terms. No redistribution.","classification":"conditional"}`)
	if err = os.WriteFile(path("candidate-rights.json"), candidate, 0600); err != nil {
		return nil, err
	}
	spec := map[string]any{
		"job_id": id, "experiment_id": "writing-" + id, "arm_id": "voice-lora", "role": "write.human", "recipe_id": "lora-sft", "base": base.pin, "dataset_split": "train",
		"evaluation": map[string]any{"suite_id": generated.Suite["id"], "suite_revision": generated.Suite["revision"], "grader_revision": generated.Suite["grader_revision"], "case_manifest_sha256": cases["case_manifest_sha256"], "split": "heldout", "primary_metric": "pass_rate", "min_delta": 0.01, "guardrails": map[string]float64{"refusal_rate": 0.01}},
		"output":     map[string]any{"path": path("adapter"), "kind": "adapter", "format": "safetensors"},
		"capacity":   map[string]any{"ram_peak_bytes": 16 << 30, "vram_peak_bytes": 12 << 30, "gpu_required": true, "disk_paths": []any{map[string]any{"path": dir, "role": "candidate-output", "peak_bytes": 8 << 30}}},
		"rights":     map[string]any{"ref": path("candidate-rights.json"), "sha256": fmt.Sprintf("%x", sha256.Sum256(candidate)), "license": "Private local use under the base model and writing sample terms. No redistribution.", "classification": "conditional", "uses": []string{"local_inference"}},
		"overrides":  map[string]int{"batch_size": 1, "gradient_accumulation": 16, "max_seq_len": 1024},
	}
	body, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(path("input.json"), body, 0600); err != nil {
		return nil, err
	}
	if _, err = run(ctx, "plans", "create", "--input", path("input.json"), "--dataset", file, "--out", path("plan.json"), "--verify-digests", "--json"); err != nil {
		return nil, err
	}
	if _, err = run(ctx, "plans", "pin-tools", "--file", path("plan.json"), "--out", path("pinned.json"), "--gpu", "--json"); err != nil {
		return nil, err
	}
	keep = true // A failed response can still mean the ledger accepted the plan.
	if _, err = run(ctx, "jobs", "create", "--plan", path("pinned.json"), "--json"); err != nil {
		return nil, err
	}
	return map[string]any{"jobId": id, "base": base.Model, "dataset": file, "evaluation": path("suite.json"), "plan": path("pinned.json")}, nil
}
