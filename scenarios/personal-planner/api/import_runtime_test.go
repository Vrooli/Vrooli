package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"

	portabilityH "personal-planner/handlers/portability"
	"personal-planner/internal/portability"
	"personal-planner/internal/workspaceaccess"
)

// [REQ:PLAN-P1-010]
func TestPrivateWorkspaceReferenceScaleAsyncImport(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	deadline := time.Now().Add(time.Hour)
	const sourceSubject = "synthetic-restore-source"
	const destinationSubject = "synthetic-restore-destination"
	source := workspaceJWT(t, key, sourceSubject, testAudience, deadline)
	destination := workspaceJWT(t, key, destinationSubject, testAudience, deadline)
	other := workspaceJWT(t, key, "synthetic-restore-other", testAudience, deadline)

	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(func() { stop() })
	client := workspaceconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	for _, token := range []string{source, destination} {
		_, err := client.GetProfile(t.Context(), workspaceRequest(&workspacev1.GetProfileRequest{}, token))
		require.NoError(t, err)
	}
	seedExportFixture(t, root, sourceSubject)
	export := exportRequest(t, server, http.MethodPost, portabilityH.ExportJobsPath, source, uuid.NewString(), http.StatusAccepted)
	require.Eventually(t, func() bool {
		export = exportRequest(t, server, http.MethodGet, portabilityH.ExportJobsPath+"/"+export.ID, source, "", http.StatusOK)
		return export.State == "ready"
	}, 10*time.Second, 5*time.Millisecond)
	file, err := os.Open(exportArtifact(t, root, export.ID))
	require.NoError(t, err)
	defer file.Close()
	// A local read-only file models a browser's upload stream without
	// counting a second in-memory source package against import memory.
	hasher := sha256.New()
	_, err = io.Copy(hasher, file)
	require.NoError(t, err)
	digest := hex.EncodeToString(hasher.Sum(nil))
	_, err = file.Seek(0, io.SeekStart)
	require.NoError(t, err)

	db := importFixtureDB(t, root, destinationSubject)
	assertImportFacts(t, db, 0, 0, 0, 0)
	runtime.GC()
	var baseline runtime.MemStats
	runtime.ReadMemStats(&baseline)
	peak := baseline.HeapAlloc
	command := uuid.NewString()
	base := portabilityH.ImportJobsPath
	started := time.Now()
	job := importJobRequest(t, server, http.MethodPost, base, destination, command, "", file, http.StatusAccepted)
	require.Equal(t, "queued", job.State)
	require.Equal(t, export.Bytes, job.Bytes)
	path := base + "/" + job.ID
	latest := importLatest(t, server, other)
	require.Nil(t, latest)
	importJobRequest(t, server, http.MethodGet, path, other, "", "", nil, http.StatusNotFound)
	importJobRequest(t, server, http.MethodDelete, path, other, "", "", nil, http.StatusNotFound)
	importJobRequest(t, server, http.MethodPost, path+"/apply", other, "", digest, nil, http.StatusNotFound)

	job = waitImport(t, server, path, destination, &peak)
	require.Equal(t, "previewed", job.State, job.Failure)
	require.NotNil(t, job.Preview)
	require.True(t, job.Preview.CanRestore)
	require.Equal(t, digest, job.Preview.Digest)
	require.Equal(t, 1, job.Preview.FocusNeedsReview)
	require.Equal(t, 21004, job.Records)
	require.Equal(t, 1000, job.Preview.Counts["work_items"])
	require.Equal(t, 10000, job.Preview.Counts["calendar_events"])
	require.Equal(t, 10000, job.Preview.Counts["manual_actuals"])
	require.NotContains(t, job.Preview.Counts, "provider_connections")
	require.Less(t, peak-baseline.HeapAlloc, uint64(job.Bytes), "import validation must not retain the full serialized payload")
	t.Logf("reference preview: records=%d bytes=%d baseline_heap=%d sampled_peak_heap=%d heap_delta=%d wall=%s",
		job.Records, job.Bytes, baseline.HeapAlloc, peak, peak-baseline.HeapAlloc, time.Since(started))
	assertImportFacts(t, db, 0, 0, 0, 0)

	staged := findImportFile(t, root, job.ID)
	info, err := os.Stat(staged)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	stop()
	server, stop = openWorkspaceRuntime(t, root, config)
	replay := importJobRequest(t, server, http.MethodPost, base, destination, command, "", strings.NewReader("{}"), http.StatusAccepted)
	require.Equal(t, job.ID, replay.ID)
	require.Equal(t, "previewed", replay.State)
	require.Equal(t, job.ID, importLatest(t, server, destination).ID)
	wrong := sha256.Sum256([]byte("unreviewed content"))
	importJobRequest(t, server, http.MethodPost, path+"/apply", destination, "", hex.EncodeToString(wrong[:]), nil, http.StatusConflict)

	runtime.GC()
	runtime.ReadMemStats(&baseline)
	peak = baseline.HeapAlloc
	started = time.Now()
	queued := importJobRequest(t, server, http.MethodPost, path+"/apply", destination, "", digest, nil, http.StatusAccepted)
	require.Equal(t, "apply_queued", queued.State)
	job = waitImport(t, server, path, destination, &peak)
	require.Equal(t, "restored", job.State, job.Failure)
	require.Less(t, peak-baseline.HeapAlloc, uint64(job.Bytes), "import apply must not retain the full serialized payload")
	t.Logf("reference apply: records=%d bytes=%d baseline_heap=%d sampled_peak_heap=%d heap_delta=%d wall=%s",
		job.Records, job.Bytes, baseline.HeapAlloc, peak, peak-baseline.HeapAlloc, time.Since(started))
	assertImportFacts(t, db, 1000, 10000, 10000, 1)
	var state string
	require.NoError(t, db.QueryRow(`SELECT state FROM focus_sessions WHERE id='fixture-timer'`).Scan(&state))
	require.Equal(t, "needs_review", state)
	var eventOwners int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM calendar_event_owners WHERE owner_subject=?`, destinationSubject).Scan(&eventOwners))
	require.Equal(t, 10000, eventOwners)
	require.Eventually(t, func() bool { _, err := os.Stat(staged); return os.IsNotExist(err) }, time.Second, time.Millisecond)
	replay = importJobRequest(t, server, http.MethodPost, path+"/apply", destination, "", digest, nil, http.StatusAccepted)
	require.Equal(t, "restored", replay.State)
	require.Equal(t, job.ID, replay.ID)
	importJobRequest(t, server, http.MethodDelete, path, destination, "", "", nil, http.StatusConflict)

	// Recreate a crash after the private transaction committed and before
	// the routing receipt advanced. Restart must find the existing private
	// receipt and release the same staged bytes without repeating writes.
	stop()
	copySyntheticImport(t, exportArtifact(t, root, export.ID), staged)
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "workspaces", "routing.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	routing, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	_, err = routing.ExecContext(t.Context(), `UPDATE workspace_import_jobs SET state='committing',owner_subject=? WHERE id=?`, destinationSubject, job.ID)
	require.NoError(t, err)
	require.NoError(t, routing.Close())
	server, stop = openWorkspaceRuntime(t, root, config)
	recovered := waitImport(t, server, path, destination, nil)
	require.Equal(t, "restored", recovered.State, recovered.Failure)
	require.True(t, recovered.Preview.AlreadyRestored)
	assertImportFacts(t, db, 1000, 10000, 10000, 1)
	require.Eventually(t, func() bool { _, err := os.Stat(staged); return os.IsNotExist(err) }, time.Second, time.Millisecond)

}

func TestPrivateWorkspaceAsyncImportFailureAndCancel(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	const subject = "synthetic-import-faults"
	owner := workspaceJWT(t, key, subject, testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	path := portabilityH.ImportJobsPath
	response, clean := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, owner, nil, "")
	require.Equal(t, http.StatusOK, response.StatusCode)
	t.Run("invalid record does not reveal values or change destination", func(t *testing.T) {
		var raw struct {
			Format      string                     `json:"format"`
			Version     int                        `json:"version"`
			ExportedAt  string                     `json:"exported_at"`
			Timezone    string                     `json:"timezone"`
			Collections map[string]json.RawMessage `json:"collections"`
		}
		require.NoError(t, json.Unmarshal(clean, &raw))
		raw.Collections["manual_actuals"] = json.RawMessage(`[{"partial":"fixture-private-content"}]`)
		bad, err := json.Marshal(raw)
		require.NoError(t, err)
		badJob := importJobRequest(t, server, http.MethodPost, path, owner, uuid.NewString(), "", strings.NewReader(string(bad)), http.StatusAccepted)
		badPath := path + "/" + badJob.ID
		badJob = waitImport(t, server, badPath, owner, nil)
		require.Equal(t, "failed", badJob.State)
		require.Equal(t, "manual_actuals record 1 has invalid or unsupported fields", badJob.Failure)
		require.Nil(t, badJob.Preview)
		require.Empty(t, findImportFile(t, root, badJob.ID))
	})
	t.Run("discard validated upload", func(t *testing.T) {
		job := importJobRequest(t, server, http.MethodPost, path, owner, uuid.NewString(), "", strings.NewReader(string(clean)), http.StatusAccepted)
		statusPath := path + "/" + job.ID
		job = waitImport(t, server, statusPath, owner, nil)
		require.Equal(t, "previewed", job.State, job.Failure)
		require.NotEmpty(t, findImportFile(t, root, job.ID))
		digest := job.Preview.Digest
		job = importJobRequest(t, server, http.MethodDelete, statusPath, owner, "", "", nil, http.StatusOK)
		require.Equal(t, "canceled", job.State)
		require.Nil(t, job.Preview)
		require.Empty(t, findImportFile(t, root, job.ID))
		importJobRequest(t, server, http.MethodPost, statusPath+"/apply", owner, "", digest, nil, http.StatusConflict)
	})
	db := importFixtureDB(t, root, subject)
	assertImportFacts(t, db, 0, 0, 0, 0)
	t.Run("apply rechecks an empty destination", func(t *testing.T) {
		job := importJobRequest(t, server, http.MethodPost, path, owner, uuid.NewString(), "", strings.NewReader(string(clean)), http.StatusAccepted)
		statusPath := path + "/" + job.ID
		job = waitImport(t, server, statusPath, owner, nil)
		require.Equal(t, "previewed", job.State, job.Failure)
		require.True(t, job.Preview.CanRestore)
		_, err := db.Exec(`INSERT INTO work_items(id,title,remaining_minutes,status,created_at,updated_at) VALUES(
			'owned-destination-work','Destination only',5,'open','2026-01-01T12:00:00Z','2026-01-01T12:00:00Z')`)
		require.NoError(t, err)
		importJobRequest(t, server, http.MethodPost, statusPath+"/apply", owner, "", job.Preview.Digest, nil, http.StatusAccepted)
		job = waitImport(t, server, statusPath, owner, nil)
		require.Equal(t, "failed", job.State)
		require.Equal(t, portability.ErrDestination.Error(), job.Failure)
		require.Nil(t, job.Preview)
		require.Eventually(t, func() bool { return findImportFile(t, root, job.ID) == "" }, time.Second, time.Millisecond)
	})
	assertImportFacts(t, db, 1, 0, 0, 0)

}

func waitImport(t *testing.T, server *httptest.Server, path, token string, peak *uint64) portability.RestoreJob {
	t.Helper()
	var job portability.RestoreJob
	require.Eventually(t, func() bool {
		job = importJobRequest(t, server, http.MethodGet, path, token, "", "", nil, http.StatusOK)
		if peak != nil {
			var sample runtime.MemStats
			runtime.ReadMemStats(&sample)
			*peak = max(*peak, sample.HeapAlloc)
		}
		switch job.State {
		case "previewed", "restored", "failed", "canceled":
			return true
		default:
			return false
		}
	}, 25*time.Second, 5*time.Millisecond)
	return job
}

func importJobRequest(t *testing.T, server *httptest.Server, method, path, token, key, digest string, body io.Reader, status int) portability.RestoreJob {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, body)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set(portabilityH.ImportKeyHeader, key)
	}
	if digest != "" {
		req.Header.Set(portabilityH.DigestHeader, digest)
	}
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, status, resp.StatusCode, string(raw))
	require.Equal(t, "private, no-store", resp.Header.Get("Cache-Control"))
	var job portability.RestoreJob
	if status == 200 || status == 202 {
		require.NoError(t, json.Unmarshal(raw, &job))
	}
	return job
}

func importLatest(t *testing.T, server *httptest.Server, token string) *portability.RestoreJob {
	t.Helper()
	resp, data := portabilityRequest(t, server, http.MethodGet, portabilityH.ImportJobsPath, token, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var envelope struct{ Job *portability.RestoreJob }
	require.NoError(t, json.Unmarshal(data, &envelope))
	return envelope.Job
}

func findImportFile(t *testing.T, root, id string) string {
	t.Helper()
	matched := ""
	require.NoError(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Name() == id+".upload" {
			matched = path
		}
		return err
	}))
	return matched
}

func copySyntheticImport(t *testing.T, source, target string) {
	t.Helper()
	input, err := os.Open(source)
	require.NoError(t, err)
	defer input.Close()
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	require.NoError(t, err)
	_, err = io.Copy(output, input)
	require.NoError(t, err)
	require.NoError(t, output.Close())
}

func importFixtureDB(t *testing.T, root, subject string) *sql.DB {
	t.Helper()
	key := workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", subject)
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "workspaces", key+".db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func assertImportFacts(t *testing.T, db *sql.DB, work, events, actuals, receipts int) {
	t.Helper()
	var gotWork, gotEvents, gotActuals, gotReceipts, connections int
	require.NoError(t, db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM work_items),
		(SELECT COUNT(*) FROM calendar_events),
		(SELECT COUNT(*) FROM manual_actuals),
		(SELECT COUNT(*) FROM workspace_restore_receipts),
		(SELECT COUNT(*) FROM provider_connections)`).Scan(&gotWork, &gotEvents, &gotActuals, &gotReceipts, &connections))
	require.Equal(t, [5]int{work, events, actuals, receipts, 0}, [5]int{gotWork, gotEvents, gotActuals, gotReceipts, connections})
}
