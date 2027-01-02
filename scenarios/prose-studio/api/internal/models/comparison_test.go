package models

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBlindReadingsAndFailedGates(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_ROOT", root)
	db := catalogDB(t)
	id := "voice-fiction"
	dir := filepath.Join(root, "work", "prose-studio", id)
	require.NoError(t, os.MkdirAll(dir, 0700))
	plan := filepath.Join(dir, "pinned.json")
	file := filepath.Join(dir, "dataset.json")
	sha := checksum("plan")
	manifest := checksum("case")
	write := func(name string, v any) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(encode(v)), 0600))
	}
	write("pinned.json", object{"plan_sha256": sha, "evaluation": object{"case_manifest_sha256": manifest}})
	write("suite.json", object{"cases": []object{{"id": "market", "input": "Visit on May 2."}}})
	write("train.jsonl", object{"text": "In winter the market is beside the bridge."})
	_, e := db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,'set')", file)
	require.NoError(t, e)
	_, e = db.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,?,?)", id, file, plan)
	require.NoError(t, e)
	s := trainingStore{db, func(ctx context.Context, args ...string) ([]byte, error) {
		if args[1] == "suite" {
			return []byte(encode(object{"case_manifest_sha256": manifest})), nil
		}
		require.Equal(t, "gate", args[1])
		return []byte(`{"pass":true}`), nil
	}}
	job := jobRecord{ID: id, State: "evaluated", SHA: sha}
	job.Result.Artifact.Files = []artifactFile{{"adapter_model.safetensors", checksum("adapter")}}
	metrics := map[string]float64{"pass_rate": 1, "refusal_rate": 0, "p95_latency_ms": 225}
	original := evaluation{ID: id, Candidate: checksum("adapter"), Base: checksum("base"), Manifest: manifest, BaseMetrics: metrics, CandidateMetrics: metrics, Cases: []comparisonCase{{ID: "market", Base: "Come by on May 2.", Candidate: "Stop in on May 2."}}}
	call := func(op string, v any, want int) object {
		w := httptest.NewRecorder()
		s.comparison(op, job, plan, w, httptest.NewRequest("POST", "/", strings.NewReader(encode(v))))
		require.Equal(t, want, w.Code, w.Body.String())
		var result object
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		return result
	}
	for _, test := range []struct {
		name, text, vote         string
		facts, missing, eligible bool
	}{
		{"changed date", "Stop in on May 3.", "candidate", true, false, false},
		{"tie", "Call on May 2.", "tie", true, false, false},
		{"facts unchecked", "Visit us on May 2.", "candidate", false, false, false},
		{"missing metric", "On May 2, stop here.", "candidate", true, true, false},
		{"valid", "Stop in on May 2.", "candidate", true, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := original
			result.Cases[0].Candidate = test.text
			if test.missing {
				result.BaseMetrics = nil
			}
			job.Result.Evaluation = []byte(encode(result))
			data := call("comparison", nil, 200)
			require.Equal(t, data, call("comparison", nil, 200))
			require.Equal(t, false, data["eligible"])
			require.NotContains(t, encode(data), result.Candidate)
			item := data["cases"].([]any)[0].(object)
			vote := test.vote
			if vote == "candidate" {
				vote = "a"
				if item["b"] == test.text {
					vote = "b"
				}
			}
			body := object{"caseId": item["id"], "vote": vote, "facts": test.facts}
			require.Equal(t, test.eligible, call("votes", body, 200)["eligible"])
			body["vote"] = "reject"
			call("votes", body, 409)
			call("promote", nil, 409)
		})
	}
	job.Result.Artifact.Files[0].SHA256 = checksum("unrelated adapter")
	call("comparison", nil, 409)
	line := "On the way to a nearby village we saw a blue heron standing in the rain by a cart."
	write("train.jsonl", object{"text": line})
	require.True(t, copied(filepath.Join(dir, "train.jsonl"), []comparisonCase{{Candidate: line}}))
}
