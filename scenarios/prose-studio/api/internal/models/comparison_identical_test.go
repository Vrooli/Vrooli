package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIdenticalReadingsPreventDirectionalVotes(t *testing.T) {
	digest := checksum("evaluation")
	result := evaluation{Cases: []comparisonCase{
		{ID: "same", Base: "The market opens.", Candidate: "The market opens."},
		{ID: "trimmed", Base: "  The market opens.\n", Candidate: "The market opens.  "},
		{ID: "different", Base: "The market opens.", Candidate: "The shop opens."},
	}}
	for _, test := range []struct {
		name, caseID, vote string
		allowed            bool
	}{
		{"exact a", "same", "a", false},
		{"exact b", "same", "b", false},
		{"exact tie", "same", "tie", true},
		{"exact reject", "same", "reject", true},
		{"trimmed a", "trimmed", "a", false},
		{"trimmed b", "trimmed", "b", false},
		{"trimmed tie", "trimmed", "tie", true},
		{"trimmed reject", "trimmed", "reject", true},
		{"different a", "different", "a", true},
		{"different b", "different", "b", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			decision := vote{CaseID: checksum(digest + test.caseID), Vote: test.vote, Facts: true}
			require.Equal(t, test.allowed, result.bindVote(w, &decision, digest), w.Body.String())
			if test.allowed {
				require.Equal(t, test.caseID, decision.CaseID)
			} else {
				require.Equal(t, 422, w.Code)
			}
		})
	}
}

func TestIdenticalReadingsRevalidateEligibility(t *testing.T) {
	original := comparisonSource{Input: "Visit on May 2."}
	digest := checksum("evaluation")
	for _, test := range []struct {
		name, base, candidate string
		swap                  bool
		vote                  string
		eligible              bool
	}{
		{"old candidate vote exact", "Visit on May 2.", "Visit on May 2.", false, "b", false},
		{"old candidate vote trimmed", " Visit on May 2.\n", "Visit on May 2. ", false, "b", false},
		{"old candidate vote swapped", "Visit on May 2.", "Visit on May 2.", true, "a", false},
		{"tie stays ineligible", "Visit on May 2.", "Visit on May 2.", false, "tie", false},
		{"unvoted stays unvoted", "Visit on May 2.", "Visit on May 2.", false, "", false},
		{"legitimate candidate vote", "Come by on May 2.", "Stop in on May 2.", false, "b", true},
		{"legitimate swapped vote", "Come by on May 2.", "Stop in on May 2.", true, "a", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := comparisonCase{ID: "market", Base: test.base, Candidate: test.candidate}
			locked := ""
			if test.vote != "" {
				locked = encode(vote{CaseID: c.ID, Vote: test.vote, Facts: true})
			}
			reading, eligible, err := c.blindReading(digest, original, locked, test.swap)
			require.NoError(t, err)
			require.Equal(t, test.eligible, eligible)
			require.Equal(t, test.vote, reading.Vote)
		})
	}
}

type comparisonHarness struct {
	t            *testing.T
	s            trainingStore
	db           *sql.DB
	job          jobRecord
	plan, digest string
}

func newComparisonHarness(t *testing.T, base, candidate string) comparisonHarness {
	t.Helper()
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
	_, err := db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,'set')", file)
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,?,?)", id, file, plan)
	require.NoError(t, err)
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
	result := evaluation{
		ID: id, Candidate: checksum("adapter"), Base: checksum("base"), Manifest: manifest,
		BaseMetrics: metrics, CandidateMetrics: metrics,
		Cases: []comparisonCase{{ID: "market", Base: base, Candidate: candidate}},
	}
	job.Result.Evaluation = []byte(encode(result))
	return comparisonHarness{
		t: t, s: s, db: db, job: job, plan: plan,
		digest: checksum(string(job.Result.Evaluation)),
	}
}

func (h comparisonHarness) call(op string, v any, want int) object {
	h.t.Helper()
	w := httptest.NewRecorder()
	h.s.comparison(op, h.job, h.plan, w, httptest.NewRequest("POST", "/", strings.NewReader(encode(v))))
	require.Equal(h.t, want, w.Code, w.Body.String())
	var result object
	require.NoError(h.t, json.Unmarshal(w.Body.Bytes(), &result))
	return result
}

func (h comparisonHarness) item(result object) object {
	h.t.Helper()
	return result["cases"].([]any)[0].(object)
}

func TestIdenticalComparisonRejectsNewDirectionalVotesAndKeepsNoAutomaticVote(t *testing.T) {
	h := newComparisonHarness(t, "Visit on May 2.", "  Visit on May 2. \n")
	view := h.call("comparison", nil, 200)
	require.Equal(t, false, view["eligible"])
	item := h.item(view)
	_, present := item["vote"]
	require.False(t, present, "reading must not receive an automatic vote")

	for _, direction := range []string{"a", "b"} {
		h.call("votes", object{"caseId": item["id"], "vote": direction, "facts": true}, 422)
	}
	var voted int
	require.NoError(t, h.db.QueryRow(
		"SELECT count(*) FROM training_readings WHERE job=? AND digest=? AND case_id=? AND vote<>''",
		h.job.ID, h.digest, "market",
	).Scan(&voted))
	require.Zero(t, voted, "rejected directional votes must not be stored")

	recorded := h.call("votes", object{"caseId": item["id"], "vote": "tie", "facts": true}, 200)
	require.Equal(t, false, recorded["eligible"])
	tieItem := h.item(recorded)
	require.Equal(t, "tie", tieItem["vote"])

	h.call("votes", object{"caseId": item["id"], "vote": "reject", "facts": true}, 409)
	after := h.call("comparison", nil, 200)
	require.Equal(t, false, after["eligible"])
	require.Equal(t, "tie", h.item(after)["vote"], "locked tie must stay immutable")
}

func TestIdenticalComparisonRevalidatesLegacyDirectionalVote(t *testing.T) {
	h := newComparisonHarness(t, "Visit on May 2.", " Visit on May 2.\n")
	old := encode(vote{CaseID: "market", Vote: "b", Facts: true})
	_, err := h.db.Exec(
		"INSERT INTO training_readings VALUES(?,?,?,?,?)",
		h.job.ID, h.digest, "market", 0, old,
	)
	require.NoError(t, err)

	view := h.call("comparison", nil, 200)
	require.Equal(t, false, view["eligible"], "legacy directional vote on identical text cannot count")
	item := h.item(view)
	require.Equal(t, "b", item["vote"], "legacy vote remains visible")

	h.call("votes", object{"caseId": item["id"], "vote": "tie", "facts": true}, 409)
	var stored string
	require.NoError(t, h.db.QueryRow(
		"SELECT vote FROM training_readings WHERE job=? AND digest=? AND case_id=?",
		h.job.ID, h.digest, "market",
	).Scan(&stored))
	require.Equal(t, old, stored, "legacy vote must not be rewritten")
}

func TestDifferentComparisonKeepsLegitimateDirectionalVoteEligible(t *testing.T) {
	h := newComparisonHarness(t, "Come by on May 2.", "Stop in on May 2.")
	old := encode(vote{CaseID: "market", Vote: "b", Facts: true})
	_, err := h.db.Exec(
		"INSERT INTO training_readings VALUES(?,?,?,?,?)",
		h.job.ID, h.digest, "market", 0, old,
	)
	require.NoError(t, err)

	view := h.call("comparison", nil, 200)
	require.Equal(t, true, view["eligible"])
	item := h.item(view)
	require.Equal(t, "b", item["vote"])

	recorded := h.call("votes", object{"caseId": item["id"], "vote": "b", "facts": true}, 200)
	require.Equal(t, true, recorded["eligible"])
}
