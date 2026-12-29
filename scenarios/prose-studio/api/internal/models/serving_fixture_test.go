package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type voiceFixture struct {
	root     string
	db       *sql.DB
	corpus   string
	artifact string
	manifest string
	plan     string
	job      jobRecord
	result   evaluation
	original map[string]string
}

func newVoiceFixture(t *testing.T) voiceFixture {
	t.Helper()
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_ROOT", root)
	t.Setenv("PROSE_STUDIO_SERVING", "on")
	require.NoError(t, os.Unsetenv("AI_GATEWAY_URL"))
	db := catalogDB(t)
	_, err := db.Exec("CREATE TABLE desk_pieces(owner TEXT,id TEXT,text TEXT); INSERT INTO desk_pieces VALUES('local','piece','Unedited draft.'),('local','other','Second draft.'),('local','third','Third draft.')")
	require.NoError(t, err)
	corpus := "corpora-" + checksum(t.Name())
	corpusBody := encode(Corpus{CorpusFields: CorpusFields{Name: "Garden"}, ID: corpus, Revision: 1, Jobs: []string{}})
	_, err = db.Exec("INSERT INTO training_corpora VALUES(?,?,?)", corpus, 1, corpusBody)
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,?)", "pilot-snapshot", corpus)
	require.NoError(t, err)
	id := "voice-pilot"
	sha := checksum("plan")
	resultManifest := checksum("cases")
	plan := filepath.Join(root, "work", "prose-studio", id, "pinned.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(plan), 0700))
	require.NoError(t, os.WriteFile(plan, []byte(encode(object{"plan_sha256": sha, "evaluation": object{"case_manifest_sha256": resultManifest}})), 0600))
	_, err = db.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,'pilot-snapshot',?)", id, plan)
	require.NoError(t, err)
	artifact := filepath.Join(root, "adapter_model.safetensors")
	require.NoError(t, os.WriteFile(artifact, []byte("fixture"), 0600))
	job := jobRecord{ID: id, State: "evaluated", SHA: sha}
	job.Result.Artifact.Files = []artifactFile{{artifact, checksum("fixture")}}
	metrics := map[string]float64{"pass_rate": 1, "refusal_rate": 0, "p95_latency_ms": 200}
	result := evaluation{
		ID: id, Candidate: checksum("fixture"), Base: checksum("base"), Manifest: resultManifest,
		BaseMetrics: metrics, CandidateMetrics: metrics,
		Cases: []comparisonCase{
			{ID: "garden", Base: "use the front gate.", Candidate: "Please use the front gate."},
			{ID: "door", Base: "close the back door.", Candidate: "Please close the back door."},
		},
	}
	original := map[string]string{"garden": "use the front gate.", "door": "close the back door."}
	return voiceFixture{root: root, db: db, corpus: corpus, artifact: artifact, manifest: "pilot-snapshot", plan: plan, job: job, result: result, original: original}
}

func servingFlagValue(args []string, flag string) string {
	for index := 0; index+1 < len(args); index++ {
		if args[index] == flag {
			return args[index+1]
		}
	}
	return ""
}

func adapterCheckJSON(f voiceFixture, ready bool) []byte {
	adapter := object{
		"id": f.job.ID, "job_id": f.job.ID, "variant_id": f.job.ID,
		"base_model_id": "garden-base:latest", "base_digest": checksum("base"), "format": "safetensors",
		"ready": ready, "artifact": object{"files": f.job.Result.Artifact.Files},
	}
	return []byte(encode(object{"adapter": adapter, "support": object{"target": "ollama", "mode": "derived_model"}}))
}

func materializeJSON(t *testing.T, f voiceFixture, args []string) []byte {
	t.Helper()
	dir := servingFlagValue(args, "--out")
	model := servingFlagValue(args, "--model-id")
	base := servingFlagValue(args, "--base-model")
	modelfile := filepath.Join(dir, "Modelfile")
	body := fmt.Sprintf("FROM %s\nADAPTER %s\n", base, f.artifact)
	require.NoError(t, os.WriteFile(modelfile, []byte(body), 0600))
	recipe := adapterRecipe{
		Schema: "model-variant-adapter-recipe/v1", AdapterID: f.job.ID, VariantID: f.job.ID, JobID: f.job.ID,
		Target: "ollama", Mode: "derived_model", BaseModel: base, BaseDigest: checksum("base"),
		AdapterPath: f.artifact, AdapterSHA256: checksum("fixture"), AdapterFormat: "safetensors",
		Files:   []adapterRecipeFile{{Kind: "ollama-modelfile", Path: modelfile, SHA256: checksum(body), Bytes: int64(len(body))}},
		Command: []string{"ollama", "create", model, "-f", modelfile},
	}
	recipePath := filepath.Join(dir, "adapter-recipe.json")
	raw, err := json.Marshal(recipe)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(recipePath, raw, 0600))
	return []byte(encode(object{"recipe": recipe, "path": recipePath}))
}

func variantPromoteJSON(f voiceFixture) []byte {
	return []byte(encode(object{"variant": object{"id": f.job.ID, "job_id": f.job.ID, "role": pilotRole, "plan_sha256": f.job.SHA}}))
}

func defaultVoiceRunner(t *testing.T, f voiceFixture, customize func(args []string) ([]byte, bool, error)) commandRunner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if customize != nil {
			if out, handled, err := customize(args); handled {
				return out, err
			}
		}
		switch args[0] + " " + args[1] {
		case "datasets verify", "jobs evaluate":
			return []byte("{}"), nil
		case "evaluation suite":
			return []byte(encode(object{"case_manifest_sha256": f.result.Manifest})), nil
		case "evaluation gate":
			return []byte(`{"pass":true}`), nil
		case "adapters check":
			return adapterCheckJSON(f, true), nil
		case "adapters materialize":
			return materializeJSON(t, f, args), nil
		case "variants promote":
			return variantPromoteJSON(f), nil
		case "variants rollback":
			return []byte(encode(object{"current": object{"id": "prior", "role": pilotRole}})), nil
		default:
			return nil, fmt.Errorf("unexpected command: %s", strings.Join(args, " "))
		}
	}
}

func recordingRunner(t *testing.T, f voiceFixture, calls *[]string, customize func(args []string) ([]byte, bool, error)) commandRunner {
	base := defaultVoiceRunner(t, f, customize)
	return func(ctx context.Context, args ...string) ([]byte, error) {
		*calls = append(*calls, args[0]+" "+args[1])
		return base(ctx, args...)
	}
}
