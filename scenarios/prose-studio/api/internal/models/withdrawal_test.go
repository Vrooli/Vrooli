package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeWithdrawalJob struct {
	state       string
	sha         string
	unavailable bool
	artifacts   []artifactFile
}

type fakeWithdrawalSystem struct {
	jobs        map[string]*fakeWithdrawalJob
	queue       map[string]string
	holds       map[string]string
	refuseQueue map[string]bool
	cancelError map[string]bool
	calls       []string
}

func newFakeWithdrawalSystem() *fakeWithdrawalSystem {
	return &fakeWithdrawalSystem{
		jobs: map[string]*fakeWithdrawalJob{}, queue: map[string]string{},
		holds: map[string]string{}, refuseQueue: map[string]bool{}, cancelError: map[string]bool{},
	}
}

func (f *fakeWithdrawalSystem) forge(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	if len(args) < 2 || args[0] != "jobs" {
		return nil, errors.New("unexpected Forge command")
	}
	if args[1] == "get" {
		id := args[len(args)-1]
		job, ok := f.jobs[id]
		if !ok || job.unavailable {
			return nil, errors.New("unavailable")
		}
		record := jobRecord{ID: id, State: job.state, SHA: job.sha, Updated: now()}
		record.Result.Artifact.Files = job.artifacts
		return []byte(encode(record)), nil
	}
	if args[1] != "cancel" {
		return nil, errors.New("unexpected Forge action")
	}
	id := withdrawalFlagValue(args, "--id")
	job, ok := f.jobs[id]
	if !ok {
		return nil, errors.New("missing job")
	}
	if f.cancelError[id] {
		return nil, errors.New("declined")
	}
	if !terminalJobState(job.state) {
		job.state = "cancelled"
	}
	return []byte("{}"), nil
}

func withdrawalFlagValue(args []string, name string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == name {
			return args[i+1]
		}
	}
	return ""
}

func (f *fakeWithdrawalSystem) capacity(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, "capacity "+strings.Join(args, " "))
	if len(args) == 0 {
		return nil, errors.New("missing command")
	}
	if args[0] == "queue" {
		report := struct {
			Waiting  []queueEntry
			Running  []queueEntry
			Finished []queueEntry
		}{}
		for id, state := range f.queue {
			entry := queueEntry{ID: "model-forge:" + id, Hold: f.holds[id]}
			switch state {
			case "queued":
				report.Waiting = append(report.Waiting, entry)
			case "starting":
				report.Running = append(report.Running, entry)
			default:
				report.Finished = append(report.Finished, entry)
			}
		}
		return []byte(encode(report)), nil
	}
	if args[0] != "job-cancel" || len(args) < 2 {
		return nil, errors.New("unexpected capacity action")
	}
	id := strings.TrimPrefix(args[1], "model-forge:")
	if f.cancelError[id] {
		return nil, errors.New("declined")
	}
	if !f.refuseQueue[id] {
		f.queue[id] = "finished"
	}
	return []byte("{}"), nil
}

func (f *fakeWithdrawalSystem) install(t *testing.T) {
	original := runCapacityCLI
	t.Cleanup(func() { runCapacityCLI = original })
	runCapacityCLI = f.capacity
}

func withdrawalSnapshotFixture(t *testing.T, root, name string, members ...string) string {
	t.Helper()
	dir := filepath.Join(root, "prose-curated-"+name)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dataset"), 0700))
	manifest := filepath.Join(dir, "dataset", "dataset.json")
	require.NoError(t, os.WriteFile(manifest, []byte("{}"), 0600))
	if members == nil {
		return manifest
	}
	rows := []object{}
	for _, id := range members {
		rows = append(rows, object{"id": id})
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "permission.json"), []byte(encode(object{"members": rows})), 0600))
	return manifest
}

func withdrawalCorpusFixture(t *testing.T, db *sql.DB, sampleID, text string) {
	t.Helper()
	c := Corpus{CorpusFields: CorpusFields{Name: "Fixture"}, ID: "set-one", Revision: 1, Jobs: []string{}}
	_, err := db.Exec("INSERT INTO training_corpora VALUES(?,?,?)", c.ID, c.Revision, encode(c))
	require.NoError(t, err)
	sample := Sample{ID: sampleID, Revision: 1, SampleFields: SampleFields{
		Text: text, Author: "writer", Source: "manual", SourceID: "source-" + sampleID,
		Use: "train", Rights: "own", Evidence: "written here", Local: true,
	}}
	_, err = db.Exec("INSERT INTO training_samples VALUES(?,?,?,?,?)", c.ID, sample.ID, encode([]string{sample.Source, sample.SourceID}), sample.Revision, encode(sample))
	require.NoError(t, err)
}

func withdrawThroughChange(t *testing.T, db *sql.DB, s trainingStore, sampleID string) {
	t.Helper()
	req := httptest.NewRequest("POST", "/", nil)
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var c Corpus
	require.NoError(t, fetch(tx, "SELECT payload FROM training_corpora WHERE id=?", &c, "set-one"))
	_, err = changeSample(s, tx, &c, "withdraw", req, sampleID, []byte("{}"))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}

func cleanupForJob(t *testing.T, db *sql.DB, jobID string) withdrawalCleanup {
	t.Helper()
	raw, ok := withdrawalCleanupFor(db, jobID)
	require.True(t, ok)
	data, err := json.Marshal(raw)
	require.NoError(t, err)
	var out withdrawalCleanup
	require.NoError(t, json.Unmarshal(data, &out))
	return out
}

func TestWithdrawalLineageScopeAuditAndBindings(t *testing.T) {
	db := catalogDB(t)
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_DATA_ROOT", root)
	withdrawalCorpusFixture(t, db, "sample-withdraw", "A quiet morning walk beside the river.")
	affected := withdrawalSnapshotFixture(t, root, "affected", "sample-withdraw", "sample-other")
	unaffected := withdrawalSnapshotFixture(t, root, "unaffected", "sample-other")
	unknown := withdrawalSnapshotFixture(t, root, "unknown")
	for _, manifest := range []string{affected, unaffected, unknown} {
		_, err := db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,'set-one')", manifest)
		require.NoError(t, err)
	}
	sha := checksum("plan")
	fake := newFakeWithdrawalSystem()
	fake.jobs["job-running"] = &fakeWithdrawalJob{state: "running", sha: sha, artifacts: []artifactFile{{Path: "/private/adapter.safetensors", SHA256: checksum("adapter")}}}
	fake.jobs["job-idle"] = &fakeWithdrawalJob{state: "planned", sha: sha}
	fake.queue["job-running"] = "starting"
	fake.queue["job-idle"] = "queued"
	fake.install(t)
	_, err := db.Exec(`INSERT INTO training_jobs(id,manifest,plan,submitted,receipt) VALUES
		('job-running',?,'plan','now','{}'),('job-idle',?,'plan','now','{}')`, affected, unaffected)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO training_bindings VALUES
		('piece-hit','job-running','r1','',''),('piece-safe','job-idle','r2','','')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO training_binding_events VALUES
		('evt-hit','d1',?,'now'),('evt-safe','d2',?,'now')`,
		encode(object{"pieceId": "piece-hit", "jobId": "job-running"}),
		encode(object{"pieceId": "piece-safe", "jobId": "job-idle"}))
	require.NoError(t, err)

	s := trainingStore{db, fake.forge}
	withdrawThroughChange(t, db, s, "sample-withdraw")

	var revoked int
	var affectedCount int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_snapshots WHERE manifest=? AND revoked=1", affected).Scan(&revoked))
	require.Equal(t, 1, revoked)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_snapshots WHERE manifest=? AND revoked=1", unknown).Scan(&revoked))
	require.Equal(t, 1, revoked, "unknown lineage must fail closed")
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_snapshots WHERE manifest=? AND revoked=0", unaffected).Scan(&affectedCount))
	require.Equal(t, 1, affectedCount, "proven unaffected revision must stay usable")
	require.NoFileExists(t, filepath.Join(filepath.Dir(filepath.Dir(affected)), "permission.json"))
	require.FileExists(t, filepath.Join(filepath.Dir(filepath.Dir(affected)), "permission.json.withdrawn"))
	require.FileExists(t, filepath.Join(filepath.Dir(filepath.Dir(unaffected)), "permission.json"))
	require.Contains(t, strings.Join(fake.calls, "\n"), "job-running")
	require.NotContains(t, strings.Join(fake.calls, "\n"), "job-idle")

	var job, receipt string
	require.NoError(t, db.QueryRow("SELECT job,coalesce(receipt,'') FROM training_bindings WHERE piece='piece-hit'").Scan(&job, &receipt))
	require.Empty(t, job)
	require.Empty(t, receipt)
	require.NoError(t, db.QueryRow("SELECT job FROM training_bindings WHERE piece='piece-safe'").Scan(&job))
	require.Equal(t, "job-idle", job)
	count := 0
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_binding_events WHERE key='evt-hit'").Scan(&count))
	require.Equal(t, 0, count)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_binding_events WHERE key='evt-safe'").Scan(&count))
	require.Equal(t, 1, count)

	var rawSample string
	require.NoError(t, db.QueryRow("SELECT payload FROM training_samples WHERE corpus='set-one' AND id='sample-withdraw'").Scan(&rawSample))
	var stored Sample
	require.NoError(t, json.Unmarshal([]byte(rawSample), &stored))
	require.True(t, stored.Withdrawn)
	require.Equal(t, "exclude", stored.Use)

	var auditCount int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_withdrawal_audit WHERE kind='withdrawn'").Scan(&auditCount))
	require.Equal(t, 1, auditCount)
	var payload string
	require.NoError(t, db.QueryRow("SELECT payload FROM training_withdrawal_audit WHERE kind='withdrawn'").Scan(&payload))
	require.Contains(t, payload, "permission.json.withdrawn")
	require.Contains(t, payload, "unresolved")
	cleanup := cleanupForJob(t, db, "job-running")
	require.Equal(t, "stopped", cleanup.State)
	require.NotEmpty(t, cleanup.VerifiedAt)
	require.Equal(t, []string{checksum("adapter")}, cleanup.ArtifactDigest)
}

func TestWithdrawalStopsScheduledHeldRunningAndInterruptedJobs(t *testing.T) {
	for _, tc := range []struct {
		name, state, queue, submitted string
	}{
		{"scheduled", "planned", "queued", "now"},
		{"held", "planned", "queued", "now"},
		{"running", "running", "starting", "now"},
		{"interrupted", "interrupted", "finished", "now"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := catalogDB(t)
			root := t.TempDir()
			t.Setenv("MODEL_FORGE_DATA_ROOT", root)
			withdrawalCorpusFixture(t, db, "sample-withdraw", "The bridge crosses the river before noon.")
			manifest := withdrawalSnapshotFixture(t, root, "lineage", "sample-withdraw")
			_, err := db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,'set-one')", manifest)
			require.NoError(t, err)
			sha := checksum("plan")
			fake := newFakeWithdrawalSystem()
			fake.jobs["job-target"] = &fakeWithdrawalJob{state: tc.state, sha: sha}
			fake.queue["job-target"] = tc.queue
			if tc.name == "held" {
				fake.holds["job-target"] = "noRoom"
			}
			fake.install(t)
			_, err = db.Exec("INSERT INTO training_jobs(id,manifest,plan,submitted,receipt) VALUES('job-target',?,'plan',?,'{}')", manifest, tc.submitted)
			require.NoError(t, err)
			s := trainingStore{db, fake.forge}
			withdrawThroughChange(t, db, s, "sample-withdraw")
			cleanup := cleanupForJob(t, db, "job-target")
			require.Equal(t, "stopped", cleanup.State)
			require.Equal(t, "cancelled", cleanup.ForgeState)
			require.Equal(t, "finished", cleanup.QueueState)
			require.NotEmpty(t, cleanup.VerifiedAt)
			joined := strings.Join(fake.calls, "\n")
			if tc.queue != "finished" {
				require.Contains(t, joined, "capacity job-cancel model-forge:job-target --json")
			}
			require.Contains(t, joined, "jobs cancel --id job-target")
		})
	}
}

func TestWithdrawalNeverClaimsUnconfirmedStop(t *testing.T) {
	db := catalogDB(t)
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_DATA_ROOT", root)
	withdrawalCorpusFixture(t, db, "sample-withdraw", "Every weekday the ferry leaves at seven.")
	manifest := withdrawalSnapshotFixture(t, root, "lineage", "sample-withdraw")
	_, err := db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,'set-one')", manifest)
	require.NoError(t, err)
	sha := checksum("plan")
	fake := newFakeWithdrawalSystem()
	fake.jobs["job-stuck"] = &fakeWithdrawalJob{state: "running", sha: sha}
	fake.queue["job-stuck"] = "starting"
	fake.refuseQueue["job-stuck"] = true
	fake.install(t)
	_, err = db.Exec("INSERT INTO training_jobs(id,manifest,plan,submitted,receipt) VALUES('job-stuck',?,'plan','now','{}')", manifest)
	require.NoError(t, err)
	s := trainingStore{db, fake.forge}
	withdrawThroughChange(t, db, s, "sample-withdraw")
	cleanup := cleanupForJob(t, db, "job-stuck")
	require.Equal(t, "stop-unverified", cleanup.State)
	require.Empty(t, cleanup.VerifiedAt)
	require.Contains(t, cleanup.Reason, "did not confirm")
	require.NotContains(t, strings.ToLower(cleanup.State), "stopped")
	var receipt string
	require.NoError(t, db.QueryRow("SELECT payload FROM training_withdrawal_audit WHERE kind='cleanup'").Scan(&receipt))
	require.Contains(t, receipt, `"state":"stop-unverified"`)
}

func TestWithdrawalInvalidatesStaleReplayAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		for range 2 {
			_, err = db.Exec(Schema)
			require.NoError(t, err)
		}
		return db
	}
	db := open()
	mux := http.NewServeMux()
	Register(mux, db)
	send := func(mux *http.ServeMux, method, route string, body any, key, revision string) (int, map[string]any) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/models/"+route, strings.NewReader(encode(body)))
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("If-Match", revision)
		mux.ServeHTTP(w, req)
		var out object
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, corpus := send(mux, "POST", "corpora", object{"name": "Replay set"}, "c1", "0")
	require.Equal(t, 200, code, corpus)
	set := corpus["id"].(string)
	row := object{"title": "Ferry", "sourceId": "ferry", "text": "The morning ferry leaves at seven.", "use": "train", "authorId": "writer", "rights": "own", "evidence": "mine", "localInference": true}
	code, _ = send(mux, "POST", "corpora/"+set+"/samples", row, "s1", "1")
	require.Equal(t, 200, code)
	require.Equal(t, 2, revision(t, db, set))
	code, started := send(mux, "POST", "corpora/"+set+"/imports", object{}, "i1", "2")
	require.Equal(t, 200, code, started)
	importID := started["id"].(string)
	chunkPath := "corpora/" + set + "/imports/" + importID + "/chunks/0"
	code, _ = send(mux, "PUT", chunkPath, object{"rows": []object{{"text": "A quiet lane runs toward the harbor.", "authorId": "writer", "rights": "own", "evidence": "mine", "localInference": true, "use": "train"}}}, "ch1", "2")
	require.Equal(t, 200, code)
	code, preview := send(mux, "POST", "corpora/"+set+"/imports/"+importID+"/preview", object{}, "preview-key", "2")
	require.Equal(t, 200, code, preview)
	require.Equal(t, 1., preview["accepted"])
	var sampleID string
	require.NoError(t, db.QueryRow("SELECT id FROM training_samples WHERE corpus=?", set).Scan(&sampleID))
	code, _ = send(mux, "POST", "corpora/"+set+"/samples/"+sampleID+"/withdraw", object{}, "w1", "2")
	require.Equal(t, 200, code)
	var actions, chunks int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_actions WHERE key='preview-key'").Scan(&actions))
	require.Equal(t, 0, actions)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_chunks").Scan(&chunks))
	require.Equal(t, 0, chunks)
	require.NoError(t, db.Close())

	db = open()
	t.Cleanup(func() { db.Close() })
	mux = http.NewServeMux()
	Register(mux, db)
	var audits int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_withdrawal_audit WHERE kind='withdrawn'").Scan(&audits))
	require.Equal(t, 1, audits)
	code, replay := send(mux, "POST", "corpora/"+set+"/imports/"+importID+"/preview", object{}, "preview-key", "3")
	require.NotEqual(t, 200, code)
	require.Nil(t, replay["accepted"])
	var text string
	require.NoError(t, db.QueryRow("SELECT json_extract(payload,'$.text') FROM training_samples WHERE id=?", sampleID).Scan(&text))
	require.Equal(t, "The morning ferry leaves at seven.", text)
}

func revision(t *testing.T, db *sql.DB, corpus string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow("SELECT revision FROM training_corpora WHERE id=?", corpus).Scan(&n))
	return n
}
