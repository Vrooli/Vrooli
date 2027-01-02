package models

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type reviewFixture struct {
	db       *sql.DB
	root     string
	manifest string
	planPath string
	body     submission
}

func makeReviewFixture(t *testing.T) reviewFixture {
	t.Helper()
	t.Setenv("PROSE_STUDIO_TRAINING", "on")
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_ROOT", root)
	dataRoot := filepath.Join(root, "datasets")
	t.Setenv("MODEL_FORGE_DATA_ROOT", dataRoot)
	db := catalogDB(t)
	snapshotDir := filepath.Join(dataRoot, "prose-curated-garden")
	manifestPath := filepath.Join(snapshotDir, "dataset", "dataset.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(manifestPath), 0700))
	permissionPath := filepath.Join(snapshotDir, "permission.json")
	permission := `{"id":"garden","revision":"rev-1","confirmed":true,"license":"Private training only","normalization":"passages-v1","reviewer":"operator"}`
	require.NoError(t, os.WriteFile(permissionPath, []byte(permission), 0600))
	permissionSHA := checksum(permission)
	manifest := `{"id":"garden","revision":"rev-1","rights":{"ref":"` + permissionPath + `","sha256":"` + permissionSHA + `","license":"Private training only","classification":"conditional","uses":["model_training","local_inference"]}}`
	require.NoError(t, os.WriteFile(manifestPath, []byte(manifest), 0600))
	digest := strings.Repeat("a", 64)
	dir := filepath.Join(root, "work", "prose-studio", "job-1")
	require.NoError(t, os.MkdirAll(dir, 0700))
	planPath := filepath.Join(dir, "pinned.json")
	plan := object{
		"job_id": "job-1", "plan_sha256": digest, "role": "prose.private.job-1",
		"recipe":         object{"id": "lora-sft"},
		"base":           object{"model_id": "base-model", "revision": "r1", "source": "file://base", "format": "safetensors", "files": []object{{"path": "model.safetensors", "bytes": 1 << 30}}},
		"output":         object{"path": filepath.Join(dir, "adapter"), "format": "safetensors", "kind": "adapter"},
		"dataset":        object{"id": "garden", "revision": "rev-1", "manifest_sha256": checksum(manifest), "split": "train", "rights_ref": permissionPath, "rights_sha256": permissionSHA},
		"dataset_rights": object{"ref": permissionPath, "sha256": permissionSHA, "license": "Private training only", "classification": "conditional", "uses": []string{"model_training", "local_inference"}},
		"rights":         object{"ref": permissionPath, "sha256": permissionSHA, "license": "Private training only", "classification": "conditional", "uses": []string{"local_inference"}},
		"capacity":       object{"ram_peak_bytes": 4 << 30, "vram_peak_bytes": 2 << 30, "disk_paths": []object{{"path": dir, "peak_bytes": 1 << 30}}},
	}
	planData, err := json.Marshal(plan)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(planPath, planData, 0600))
	_, err = db.Exec("INSERT INTO training_snapshots(manifest,corpus,revision,digest) VALUES(?,?,?,?)", manifestPath, "garden", 1, checksum("rows"))
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,?,?)", "job-1", manifestPath, planPath)
	require.NoError(t, err)
	return reviewFixture{
		db: db, root: root, manifest: manifestPath, planPath: planPath,
		body: submission{JobID: "job-1", PlanSHA256: digest, Estimate: "15m", Reclaim: true, After: "1h", Confirmation: "I reviewed the plan and authorize training"},
	}
}

func (f reviewFixture) snapshot() reviewSnapshot {
	return reviewSnapshot{Manifest: f.manifest, Corpus: "garden", Revision: 1, Digest: checksum("rows")}
}

func (f reviewFixture) seedSubmitted(t *testing.T, body submission) {
	t.Helper()
	ev := collectReviewEvidence(body, f.planPath, f.manifest, f.snapshot())
	receipt, err := marshalStoredReview(ev.Fields)
	require.NoError(t, err)
	_, err = f.db.Exec("UPDATE training_jobs SET submitted=?,receipt=? WHERE id=?", now(), receipt, body.JobID)
	require.NoError(t, err)
}

func (f reviewFixture) rewritePlan(t *testing.T, mutate func(object)) {
	t.Helper()
	var plan object
	data, err := os.ReadFile(f.planPath)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &plan))
	mutate(plan)
	data, err = json.Marshal(plan)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(f.planPath, data, 0600))
}

func TestReviewReplayBindsContext(t *testing.T) {
	t.Run("identical review replays", func(t *testing.T) {
		f := makeReviewFixture(t)
		f.seedSubmitted(t, f.body)
		replay, err := (trainingStore{f.db, nil}).reserve(t.Context(), f.body)
		require.NoError(t, err)
		require.True(t, replay)
	})
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, f reviewFixture) submission
		field  string
	}{
		{"estimate changes", func(_ *testing.T, f reviewFixture) submission {
			body := f.body
			body.Estimate = "20m"
			return body
		}, "runEstimate"},
		{"window changes", func(_ *testing.T, f reviewFixture) submission {
			body := f.body
			body.After = "2h"
			return body
		}, "windowAfter"},
		{"reclaim changes", func(_ *testing.T, f reviewFixture) submission {
			body := f.body
			body.Reclaim = false
			return body
		}, "allowReclaim"},
		{"plan destination changes", func(t *testing.T, f reviewFixture) submission {
			f.rewritePlan(t, func(plan object) {
				plan["output"] = object{"path": filepath.Join(f.root, "elsewhere"), "format": "safetensors", "kind": "adapter"}
			})
			return f.body
		}, "planDestination"},
		{"snapshot digest changes", func(t *testing.T, f reviewFixture) submission {
			_, err := f.db.Exec("UPDATE training_snapshots SET digest=? WHERE manifest=?", checksum("changed rows"), f.manifest)
			require.NoError(t, err)
			return f.body
		}, "snapshotDigest"},
		{"rights receipt changes", func(t *testing.T, f reviewFixture) submission {
			permission := `{"id":"garden","revision":"rev-2","confirmed":true,"license":"Private training only","normalization":"passages-v1","reviewer":"operator"}`
			require.NoError(t, os.WriteFile(filepath.Join(f.root, "datasets", "prose-curated-garden", "permission.json"), []byte(permission), 0600))
			return f.body
		}, "permissionSha256"},
		{"rights revoked", func(t *testing.T, f reviewFixture) submission {
			_, err := f.db.Exec("UPDATE training_snapshots SET revoked=1 WHERE manifest=?", f.manifest)
			require.NoError(t, err)
			return f.body
		}, "snapshotRevoked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := makeReviewFixture(t)
			f.seedSubmitted(t, f.body)
			body := tc.mutate(t, f)
			replay, err := (trainingStore{f.db, nil}).reserve(t.Context(), body)
			require.False(t, replay)
			var stale *staleReviewError
			require.ErrorAs(t, err, &stale)
			require.Contains(t, stale.Changes, tc.field)
		})
	}
}

func TestFirstReviewRejectsInvalidContext(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mutate  func(t *testing.T, f reviewFixture) submission
		message string
	}{
		{"revoked snapshot", func(t *testing.T, f reviewFixture) submission {
			_, err := f.db.Exec("UPDATE training_snapshots SET revoked=1 WHERE manifest=?", f.manifest)
			require.NoError(t, err)
			return f.body
		}, "snapshot or permission unavailable"},
		{"unconfirmed receipt", func(t *testing.T, f reviewFixture) submission {
			permission := `{"id":"garden","revision":"rev-1","confirmed":false}`
			require.NoError(t, os.WriteFile(filepath.Join(f.root, "datasets", "prose-curated-garden", "permission.json"), []byte(permission), 0600))
			return f.body
		}, "unavailable or unconfirmed"},
		{"receipt differs from plan", func(t *testing.T, f reviewFixture) submission {
			permission := `{"id":"garden","revision":"rev-1","confirmed":true,"license":"Changed"}`
			require.NoError(t, os.WriteFile(filepath.Join(f.root, "datasets", "prose-curated-garden", "permission.json"), []byte(permission), 0600))
			return f.body
		}, "changed since the plan was prepared"},
		{"plan digest differs from review", func(t *testing.T, f reviewFixture) submission {
			body := f.body
			body.PlanSHA256 = strings.Repeat("b", 64)
			return body
		}, "no longer matches the preview"},
		{"manifest missing", func(t *testing.T, f reviewFixture) submission {
			require.NoError(t, os.Remove(f.manifest))
			return f.body
		}, "manifest is unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := makeReviewFixture(t)
			body := tc.mutate(t, f)
			replay, err := (trainingStore{f.db, nil}).reserve(t.Context(), body)
			require.False(t, replay)
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestReserveIntentReturnsStaleFieldDiff(t *testing.T) {
	f := makeReviewFixture(t)
	f.seedSubmitted(t, f.body)
	body := f.body
	body.Estimate = "20m"
	w := httptest.NewRecorder()
	if body.reserveIntent(w, t.Context(), []*sql.DB{f.db}, nil) {
		t.Fatal("stale review was allowed to continue")
	}
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	var response struct {
		Stale bool                         `json:"stale"`
		Diff  map[string]reviewFieldChange `json:"diff"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.True(t, response.Stale)
	require.Equal(t, reviewFieldChange{From: "15m", To: "20m"}, response.Diff["runEstimate"])
}

func TestUnboundLegacyReceiptIsRejected(t *testing.T) {
	f := makeReviewFixture(t)
	_, err := f.db.Exec("UPDATE training_jobs SET submitted=?,receipt=? WHERE id=?", now(), checksum(encode(f.body)), f.body.JobID)
	require.NoError(t, err)
	replay, err := (trainingStore{f.db, nil}).reserve(t.Context(), f.body)
	require.False(t, replay)
	var stale *staleReviewError
	require.ErrorAs(t, err, &stale)
	require.Contains(t, stale.Changes, "reviewBinding")
}
