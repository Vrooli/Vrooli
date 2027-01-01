package models

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPrivateWritingSetV5(t *testing.T) {
	t.Run("records source author use and permission evidence for included samples [REQ:PS-P0-042]", func(t *testing.T) {
		db := catalogDB(t)
		c := client{mux: http.NewServeMux(), t: t}
		Register(c.mux, db)
		set := c.call("POST", "corpora", object{"name": "Private"}, 200)
		path := "corpora/" + set["id"].(string)
		c.revision = 1
		base := object{"title": "Sample", "text": "The gate opened at dawn.", "use": "train",
			"authorId": "writer", "rights": "own", "evidence": "I wrote this.", "localInference": true}
		for _, field := range []string{"authorId", "evidence", "rights", "localInference"} {
			missing := object{}
			for key, value := range base {
				missing[key] = value
			}
			delete(missing, field)
			c.call("POST", path+"/samples", missing, 422)
		}
		c.call("POST", path+"/samples", object{"title": "Unused", "text": "Kept out.", "authorId": "writer"}, 200)
		c.revision++
		excluded := c.call("GET", path+"/samples?q=Unused", nil, 200)["items"].([]any)[0].(object)
		require.Equal(t, "exclude", excluded["use"])
		require.Equal(t, "unknown", excluded["rights"])
		c.call("POST", path+"/samples", base, 200)
		c.revision++
		added := c.call("GET", path+"/samples?q=Sample", nil, 200)["items"].([]any)[0].(object)
		sid := added["id"].(string)
		stored := c.call("GET", path+"/samples/"+sid, nil, 200)
		require.Equal(t, "manual", stored["sourceKind"])
		require.NotEmpty(t, stored["sourceId"])
		require.Equal(t, "writer", stored["authorId"])
		require.Equal(t, "train", stored["use"])
		require.Equal(t, "own", stored["rights"])
		require.Equal(t, "I wrote this.", stored["evidence"])
		require.Equal(t, true, stored["localInference"])
		c.call("PATCH", path+"/samples/"+sid, object{"text": "Changed words."}, 200)
		c.revision++
		revoked := c.call("GET", path+"/samples/"+sid, nil, 200)
		require.Equal(t, "unknown", revoked["rights"])
		require.Equal(t, "exclude", revoked["use"])
	})

	t.Run("requires an exact scoped grant for collection [REQ:PS-P0-042]", func(t *testing.T) {
		var opens, closes atomic.Int32
		c, path, _ := collectorClient(t, func(ctx context.Context, args ...string) ([]byte, error) {
			if args[0] == "open" {
				opens.Add(1)
			}
			if args[0] == "close" {
				closes.Add(1)
			}
			return disposableBrowser(ctx, args...)
		})
		for key, value := range (object{"authorId": "Bad Handle", "origin": "https://letters.substack.com.other.com", "sharedTab": "invalid", "sourceKind": "x_post", "deadline": "2000-01-01T00:00:00Z", "limit": 0}) {
			req := fixtureRequest()
			req[key] = value
			c.call("POST", path+"/collections", req, 422)
		}
		require.Zero(t, opens.Load())
		created := c.call("POST", path+"/collections", fixtureRequest(), 200)
		page := awaitPage(t, c, created["id"].(string))
		require.Equal(t, "partial", page["status"])
		require.Equal(t, "writer", page["authorId"])
		require.Equal(t, "letters", page["publication"])
		require.Equal(t, "https://letters.substack.com", page["origin"])
		require.Equal(t, "substack", page["sourceKind"])
		require.NotContains(t, encode(page), fixtureTab)
		require.Equal(t, int32(1), opens.Load())
		require.Equal(t, int32(1), closes.Load())
	})

	t.Run("freezes reviewed builds before training [REQ:PS-P0-042]", func(t *testing.T) {
		t.Setenv("MODEL_FORGE_DATA_ROOT", t.TempDir())
		db := catalogDB(t)
		c := client{mux: http.NewServeMux(), t: t}
		Register(c.mux, db)
		set := c.call("POST", "corpora", object{"name": "Frozen"}, 200)
		path := "corpora/" + set["id"].(string)
		c.revision = 1
		train := object{"title": "Train", "text": "The garden gate opens at first light.", "use": "train",
			"authorId": "writer", "rights": "own", "evidence": "My own draft.", "localInference": true}
		holdout := object{"title": "Holdout", "text": "The stone bridge crosses the river.", "use": "holdout",
			"authorId": "writer", "rights": "permission", "evidence": "Written permission.", "localInference": true}
		c.call("POST", path+"/samples", train, 200)
		c.revision++
		c.call("POST", path+"/samples", holdout, 200)
		c.revision++
		require.Equal(t, true, c.call("POST", path+"/check", nil, 200)["ready"])
		tx, err := db.Begin()
		require.NoError(t, err)
		var corpus Corpus
		var raw string
		require.NoError(t, tx.QueryRow("SELECT payload FROM training_corpora WHERE id=?", set["id"]).Scan(&raw))
		require.NoError(t, json.Unmarshal([]byte(raw), &corpus))
		store := trainingStore{db, fakeFreezeRunner(t)}
		built, err := store.buildSnapshot(tx, &corpus, "build", httptest.NewRequest(http.MethodPost, "/", nil))
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		manifest := built.(*Corpus).Manifest
		require.NotEmpty(t, manifest)
		shown := c.call("GET", path, nil, 200)
		require.Equal(t, manifest, shown["manifest"])
		c.revision = int(shown["revision"].(float64))
		dir := filepath.Dir(manifest)
		trainRows, err := os.ReadFile(filepath.Join(dir, "train.jsonl"))
		require.NoError(t, err)
		holdoutRows, err := os.ReadFile(filepath.Join(dir, "heldout.jsonl"))
		require.NoError(t, err)
		require.Contains(t, string(trainRows), "garden gate opens")
		require.NotContains(t, string(trainRows), "stone bridge")
		require.Contains(t, string(holdoutRows), "stone bridge")
		require.NotContains(t, string(holdoutRows), "garden gate opens")
		permission, err := os.ReadFile(filepath.Join(dir, "..", "permission.json"))
		require.NoError(t, err)
		require.Contains(t, string(permission), `"confirmed":true`)
		require.Contains(t, string(permission), `"split":"train"`)
		require.Contains(t, string(permission), `"split":"holdout"`)
		require.NotContains(t, string(permission), "My own draft.")
		var snapshots int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM training_snapshots").Scan(&snapshots))
		require.Equal(t, 1, snapshots)
		before := checksum(string(trainRows))
		c.call("PATCH", path+"/samples/"+c.call("GET", path+"/samples?q=garden", nil, 200)["items"].([]any)[0].(object)["id"].(string), object{"text": "Changed source."}, 200)
		c.revision++
		require.NotContains(t, encode(c.call("GET", path, nil, 200)), "manifest")
		after, err := os.ReadFile(filepath.Join(dir, "train.jsonl"))
		require.NoError(t, err)
		require.Equal(t, before, checksum(string(after)))
		require.NoError(t, db.QueryRow("SELECT count(*) FROM training_snapshots").Scan(&snapshots))
		require.Equal(t, 1, snapshots)
	})

	t.Run("requires independent evaluation votes and explicit selection before serving [REQ:PS-P0-042]", func(t *testing.T) {
		f := newVoiceFixture(t)
		owner := &pilot{}
		startPilot(t, owner)
		prepareComparisonFixture(t, &f)
		var calls []string
		s := trainingStore{f.db, recordingRunner(t, f, &calls, nil)}
		call := func(op string, body any) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			s.comparison(op, f.job, f.plan, w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(encode(body))))
			return w
		}
		denied := call("promote", object{})
		require.Equal(t, http.StatusConflict, denied.Code, denied.Body.String())
		require.NotContains(t, calls, "variants promote")
		require.Equal(t, 0, voiceCount(t, f))
		initial := call("comparison", nil)
		require.Equal(t, http.StatusOK, initial.Code, initial.Body.String())
		var comparison struct {
			Cases []struct {
				ID, A, B, Original string
			}
			Eligible bool
		}
		require.NoError(t, json.Unmarshal(initial.Body.Bytes(), &comparison))
		require.False(t, comparison.Eligible)
		require.Len(t, comparison.Cases, 2)
		candidates := map[string]string{}
		for _, c := range f.result.Cases {
			candidates[f.original[c.ID]] = c.Candidate
		}
		for i, item := range comparison.Cases {
			vote := "a"
			if strings.TrimSpace(item.A) != strings.TrimSpace(candidates[item.Original]) {
				vote = "b"
			}
			reply := call("votes", object{"caseId": item.ID, "vote": vote, "facts": true})
			require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
			var result struct {
				Eligible bool
			}
			require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &result))
			require.Equal(t, i == len(comparison.Cases)-1, result.Eligible, reply.Body.String())
		}
		missing := call("promote", object{})
		require.Equal(t, http.StatusConflict, missing.Code)
		wrong := call("promote", object{"confirmation": "authorize private use"})
		require.Equal(t, http.StatusConflict, wrong.Code)
		selected := call("promote", object{"confirmation": "I reviewed this voice and authorize private use"})
		require.Equal(t, http.StatusOK, selected.Code, selected.Body.String())
		var voice PrivateVoice
		require.NoError(t, json.Unmarshal(selected.Body.Bytes(), &voice))
		require.Equal(t, f.job.ID, voice.Job)
		require.Equal(t, pilotRole, voice.Role)
		require.Equal(t, 2, voice.CanaryCases)
		require.Contains(t, calls, "variants promote")
		require.Equal(t, 1, voiceCount(t, f))
	})
}

func fakeFreezeRunner(t *testing.T) commandRunner {
	t.Helper()
	return func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) < 2 || args[0] != "datasets" {
			t.Fatalf("unexpected forge call: %v", args)
		}
		switch args[1] {
		case "scan":
			return []byte(`{"findings":[]}`), nil
		case "build":
			writeFrozenSplits(t, servingFlagValue(args, "--spec"))
			return []byte(`{}`), nil
		case "verify":
			return []byte(`{}`), nil
		default:
			t.Fatalf("unexpected forge call: %v", args)
			return nil, nil
		}
	}
}

func writeFrozenSplits(t *testing.T, specPath string) {
	t.Helper()
	raw, err := os.ReadFile(specPath)
	require.NoError(t, err)
	var spec struct {
		OutputDir string `json:"output_dir"`
		Sources   []struct {
			Path string `json:"path"`
		} `json:"sources"`
	}
	require.NoError(t, json.Unmarshal(raw, &spec))
	require.Len(t, spec.Sources, 1)
	rows, err := os.ReadFile(filepath.Join(spec.Sources[0].Path, "rows.jsonl"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(spec.OutputDir, 0700))
	for _, line := range strings.Split(strings.TrimSpace(string(rows)), "\n") {
		var row struct {
			Partition string `json:"partition"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &row))
		require.Contains(t, []string{"train", "heldout"}, row.Partition)
		file, err := os.OpenFile(filepath.Join(spec.OutputDir, row.Partition+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		require.NoError(t, err)
		_, err = file.WriteString(line + "\n")
		require.NoError(t, err)
		require.NoError(t, file.Close())
	}
}

func prepareComparisonFixture(t *testing.T, f *voiceFixture) {
	t.Helper()
	datasetDir := filepath.Join(f.root, "datasets", "prose-curated-voice", "dataset")
	require.NoError(t, os.MkdirAll(datasetDir, 0700))
	manifest := filepath.Join(datasetDir, "dataset.json")
	require.NoError(t, os.WriteFile(manifest, []byte(`{}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(datasetDir, "train.jsonl"), []byte(`{"text":"An unrelated training line about a garden gate."}`+"\n"), 0600))
	_, err := f.db.Exec("UPDATE training_snapshots SET manifest=?; UPDATE training_jobs SET manifest=?", manifest, manifest)
	require.NoError(t, err)
	suite := object{"cases": []object{
		{"id": "garden", "input": "use the front gate.", "grader": object{"kind": "rewrite_v1"}},
		{"id": "door", "input": "close the back door.", "grader": object{"kind": "rewrite_v1"}},
	}}
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(f.plan), "suite.json"), []byte(encode(suite)), 0600))
	f.job.Result.Evaluation = []byte(encode(f.result))
}
