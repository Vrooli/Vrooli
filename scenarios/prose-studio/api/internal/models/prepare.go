package models

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type trainingInput struct {
	Recipe string `json:"recipe,omitempty"`
	File   string `json:"file"`
	Base   string `json:"base"`
}

func prepareTraining(run commandRunner, stores ...*sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in trainingInput
		if !decodeBody(w, r, &in) {
			return
		}
		file, ok := in.validate(w)
		if !ok {
			return
		}
		curated := strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(file))), "prose-curated-")
		key, digest := r.Header.Get("Idempotency-Key"), checksum(encode(in))
		if curated && !allowPreparation(w, stores, file, key, digest) {
			return
		}
		for _, base := range writingBases() {
			if base.ID != in.Base {
				continue
			}
			result, err := createTrainingJob(r.Context(), run, file, base, in.Recipe)
			if err != nil {
				writeError(w, 422, err.Error())
				return
			}
			if curated {
				if err = linkJob(stores[0], result, key, digest); err != nil {
					writeError(w, 409, "The set changed during preparation. Reload your current snapshot.")
					return
				}
			}
			writeJSON(w, 201, result)
			return
		}
		writeError(w, 400, "Select an available local base model")
	}
}

func createTrainingJob(ctx context.Context, run commandRunner, file string, base writingBase, method string) (map[string]any, error) {
	if _, err := run(ctx, "datasets", "verify", "--file", file, "--json"); err != nil {
		return nil, err
	}
	if err := verifyTrainingPermission(file); err != nil {
		return nil, err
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

	result, err := planTraining(ctx, run, file, base, dir, method)
	if err != nil {
		return nil, err
	}
	keep = true // A failed response can still mean the ledger accepted the plan.
	if _, err = run(ctx, "jobs", "create", "--plan", path("pinned.json"), "--json"); err != nil {
		return nil, err
	}
	return result, nil
}

func linkJob(db *sql.DB, result object, key, digest string) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var c Corpus
	if e = fetch(tx, "SELECT c.payload FROM training_corpora c JOIN training_snapshots s ON c.id=s.corpus WHERE s.manifest=? AND s.revoked=0", &c, result["dataset"]); e != nil {
		return e
	}
	if c.Manifest != result["dataset"] || c.Archived {
		return errors.New("snapshot changed")
	}
	id := result["jobId"].(string)
	c.Jobs = append([]string{id}, c.Jobs...)
	if _, e = tx.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,?,?)", id, c.Manifest, result["plan"]); e != nil {
		return e
	}
	if e = saveCorpus(tx, &c); e != nil {
		return e
	}
	if key != "" {
		if _, e = tx.Exec("INSERT INTO training_actions VALUES(?,?,?)", key, digest, encode(result)); e != nil {
			return e
		}
	}
	return tx.Commit()
}

func (in trainingInput) validate(w http.ResponseWriter) (string, bool) {
	file, ok := safeManifestPath(in.File, forgeDataRoot())
	if !ok || filepath.Base(file) != "dataset.json" || filepath.Base(filepath.Dir(file)) != "dataset" || !strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(file))), "prose-") {
		writeError(w, 400, "Select a reviewed Prose Studio corpus")
		return "", false
	}
	if in.Recipe != "" && in.Recipe != "lora-sft" && in.Recipe != "qlora-sft" {
		writeError(w, 422, "Choose an available LoRA or QLoRA recipe")
		return "", false
	}
	if os.Getenv("PROSE_STUDIO_TRAINING") == "off" {
		writeError(w, 403, "Training disabled by installation owner")
		return "", false
	}
	return file, true
}

func allowPreparation(w http.ResponseWriter, stores []*sql.DB, file, key, digest string) bool {
	if len(key) > 160 {
		writeError(w, 400, "Invalid Idempotency-Key.")
		return false
	}
	var active int
	if len(stores) == 0 || stores[0].QueryRow("SELECT count(*) FROM training_snapshots WHERE manifest=? AND revoked=0", file).Scan(&active) != nil || active != 1 {
		writeError(w, 409, "Snapshot unavailable or withdrawn. Review the set again.")
		return false
	}
	if key != "" {
		var prior, result string
		e := stores[0].QueryRow("SELECT digest,response FROM training_actions WHERE key=?", key).Scan(&prior, &result)
		if e == nil && prior == digest {
			writeJSON(w, 201, json.RawMessage(result))
			return false
		}
		if !errors.Is(e, sql.ErrNoRows) {
			writeError(w, 409, "This preparation key is already in use.")
			return false
		}
	}
	return true
}

func verifyTrainingPermission(file string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var manifest struct {
		Rights struct {
			Ref    string
			SHA256 string
			Uses   []string
		}
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return errors.New("invalid dataset manifest")
	}
	corpus := filepath.Dir(filepath.Dir(file))
	receipt, ok := safeManifestPath(filepath.Join(corpus, "permission.json"), corpus)
	data, err := os.ReadFile(receipt)
	var consent struct{ Confirmed bool }
	if !ok || err != nil || json.Unmarshal(data, &consent) != nil || !consent.Confirmed || !slices.Contains(manifest.Rights.Uses, "model_training") || manifest.Rights.Ref != receipt || manifest.Rights.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return errors.New("dataset does not match its training permission")
	}
	return nil
}

func prepareSuite(ctx context.Context, run commandRunner, file, out string, entry recipe) (object, error) {
	suite, err := run(ctx, "evaluation", "suite", "from-dataset", "--dataset", file, "--split", "heldout", "--input-field", "text", "--grader", "rewrite_v2", "--system-prompt", "Rewrite the passage in a natural voice. Preserve every fact, negation, qualification, code, date, number, product name, UI control label, menu path, emphasized text and link exactly, in the same order. Copy privacy and consent sentences verbatim without widening or narrowing their scope. Never rename a control or add or remove a claim. Return only the rewritten passage.", "--out", out, "--json")
	if err != nil {
		return nil, err
	}
	var generated struct{ Suite map[string]any }
	if err = json.Unmarshal(suite, &generated); err != nil {
		return nil, err
	}
	digest, err := run(ctx, "evaluation", "suite", "digest", "--file", out, "--json")
	if err != nil {
		return nil, err
	}
	var cases map[string]any
	if err = json.Unmarshal(digest, &cases); err != nil {
		return nil, err
	}
	return map[string]any{"suite_id": generated.Suite["id"], "suite_revision": generated.Suite["revision"], "grader_revision": generated.Suite["grader_revision"], "case_manifest_sha256": cases["case_manifest_sha256"], "split": "heldout", "primary_metric": "pass_rate", "min_delta": entry.Evaluation.Delta, "guardrails": entry.Evaluation.Guardrails}, nil
}

func sizeAndPin(ctx context.Context, run commandRunner, dir, file string, spec object, entry recipe, minimum peaks) (peaks, error) {
	path := func(name string) string { return filepath.Join(dir, name) }
	body, err := json.Marshal(spec)
	if err != nil {
		return peaks{}, err
	}
	if err = os.WriteFile(path("input.json"), body, 0600); err != nil {
		return peaks{}, err
	}
	if _, err = run(ctx, "plans", "create", "--input", path("input.json"), "--dataset", file, "--out", path("plan.json"), "--verify-digests", "--json"); err != nil {
		return peaks{}, err
	}
	capacity, err := planCapacity(ctx, run, path("plan.json"), entry)
	if err != nil {
		return peaks{}, err
	}
	if capacity != minimum {
		spec["capacity"] = capacity.declaration(dir)
		if err = os.WriteFile(path("input.json"), []byte(encode(spec)), 0600); err != nil {
			return peaks{}, err
		}
		if _, err = run(ctx, "plans", "create", "--input", path("input.json"), "--dataset", file, "--out", path("sized.json"), "--verify-digests", "--json"); err != nil {
			return peaks{}, err
		}
		if err = os.Rename(path("sized.json"), path("plan.json")); err != nil {
			return peaks{}, err
		}
	}
	if _, err = run(ctx, "plans", "pin-tools", "--file", path("plan.json"), "--out", path("pinned.json"), "--gpu", "--json"); err != nil {
		return peaks{}, err
	}
	return capacity, nil
}

func planTraining(ctx context.Context, run commandRunner, file string, base writingBase, dir, method string) (object, error) {
	path := func(name string) string { return filepath.Join(dir, name) }
	id := filepath.Base(dir)
	if method == "" {
		method = "lora-sft"
	}
	entry, ok := recipes(ctx, run)[method]
	if !ok {
		return nil, errors.New("missing compatible Forge training recipe")
	}
	if method == "qlora-sft" && !quantizationReady(ctx, run) {
		return nil, errors.New(quantizationIssue)
	}
	suite, err := prepareSuite(ctx, run, file, path("suite.json"), entry)
	if err != nil {
		return nil, err
	}
	candidate := []byte(`{"license":"Private local use under the base model and writing sample terms. No redistribution.","classification":"conditional"}`)
	if err = os.WriteFile(path("candidate-rights.json"), candidate, 0600); err != nil {
		return nil, err
	}
	measurement, err := measure(ctx, dir, base, file, entry)
	if err != nil {
		return nil, err
	}
	minimum := peaks{entry.Requirements.RAM << 30, entry.Requirements.VRAM << 30, entry.Requirements.Disk << 30}
	spec := map[string]any{
		"job_id": id, "experiment_id": "writing-" + id, "arm_id": "voice-" + strings.TrimSuffix(method, "-sft"), "role": "prose.private." + id, "recipe_id": entry.ID, "base": base.pin, "dataset_split": "train",
		"evaluation": suite,
		"output":     map[string]any{"path": path("adapter"), "kind": "adapter", "format": "safetensors"},
		"capacity":   minimum.declaration(dir),
		"rights":     map[string]any{"ref": path("candidate-rights.json"), "sha256": fmt.Sprintf("%x", sha256.Sum256(candidate)), "license": "Private local use under the base model and writing sample terms. No redistribution.", "classification": "conditional", "uses": []string{"local_inference"}},
		"overrides":  map[string]int{"batch_size": 1, "gradient_accumulation": 16, "max_seq_len": 1024},
	}
	capacity, err := sizeAndPin(ctx, run, dir, file, spec, entry, minimum)
	if err != nil {
		return nil, err
	}
	return map[string]any{"jobId": id, "recipe": entry.ID, "capacity": capacity, "tokenization": measurement, "role": spec["role"], "base": base.Model, "dataset": file, "evaluation": path("suite.json"), "plan": path("pinned.json")}, nil
}
