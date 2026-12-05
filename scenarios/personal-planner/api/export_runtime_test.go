package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"log"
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
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/storage"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"

	portabilityH "personal-planner/handlers/portability"
	"personal-planner/internal/portability"
	"personal-planner/internal/workspaceaccess"
)

func TestPrivateWorkspaceReferenceScaleAsyncExport(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	expires := time.Now().Add(time.Hour)
	const subject = "synthetic-reference-export-owner"
	alice := workspaceJWT(t, key, subject, testAudience, expires)
	bob := workspaceJWT(t, key, "synthetic-reference-export-other", testAudience, expires)
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	client := workspaceconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	_, err := client.GetProfile(t.Context(), workspaceRequest(&workspacev1.GetProfileRequest{}, alice))
	require.NoError(t, err)
	seedExportFixture(t, root, subject)

	runtime.GC()
	var baseline runtime.MemStats
	runtime.ReadMemStats(&baseline)
	peak := baseline.HeapAlloc
	started := time.Now()
	command := uuid.NewString()
	jobPath := portabilityH.ExportJobsPath
	job := exportRequest(t, server, http.MethodPost, jobPath, alice, command, http.StatusAccepted)
	require.Equal(t, "queued", job.State)
	require.NotEmpty(t, job.ID)
	path := jobPath + "/" + job.ID
	other := exportRequest(t, server, http.MethodGet, jobPath, bob, "", http.StatusOK)
	require.Empty(t, other.ID)
	exportRequest(t, server, http.MethodGet, path, bob, "", http.StatusNotFound)
	exportRequest(t, server, http.MethodDelete, path, bob, "", http.StatusNotFound)
	exportRequest(t, server, http.MethodGet, path+"/download", bob, "", http.StatusNotFound)
	deadline := time.Now().Add(10 * time.Second)
	for (job.State == "queued" || job.State == "running") && time.Now().Before(deadline) {
		job = exportRequest(t, server, http.MethodGet, path, alice, "", http.StatusOK)
		var sample runtime.MemStats
		runtime.ReadMemStats(&sample)
		peak = max(peak, sample.HeapAlloc)
		time.Sleep(3 * time.Millisecond)
	}
	require.Equal(t, "ready", job.State, job.Failure)
	require.GreaterOrEqual(t, job.Records, 21000)
	require.Greater(t, job.Bytes, int64(16<<20))
	require.Less(t, peak-baseline.HeapAlloc, uint64(job.Bytes/2), "streaming must not retain the serialized package")
	t.Logf("reference backup: records=%d bytes=%d baseline_heap=%d sampled_peak_heap=%d heap_delta=%d wall=%s",
		job.Records, job.Bytes, baseline.HeapAlloc, peak, peak-baseline.HeapAlloc, time.Since(started))
	retry := exportRequest(t, server, http.MethodPost, jobPath, alice, command, http.StatusAccepted)
	require.Equal(t, job.ID, retry.ID)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path+"/download", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+alice)
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, job.Bytes, resp.ContentLength)
	require.Equal(t, "private, no-store", resp.Header.Get("Cache-Control"))
	require.Contains(t, resp.Header.Get("Content-Disposition"), "attachment")
	inspectExportStream(t, resp.Body)
	require.NoError(t, resp.Body.Close())

	artifact := exportArtifact(t, root, job.ID)
	got, err := os.Stat(artifact)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), got.Mode().Perm())
	job = exportRequest(t, server, http.MethodDelete, path, alice, "", http.StatusOK)
	require.Equal(t, "canceled", job.State)
	require.NoFileExists(t, artifact)
	exportRequest(t, server, http.MethodGet, path+"/download", alice, "", http.StatusConflict)
}

func TestPrivateWorkspaceKeepsDirectExportWhenCacheUnavailable(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-export-fallback", testAudience, time.Now().Add(time.Hour))
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(paths.CacheDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(paths.CacheDir, "workspace-exports"), []byte("synthetic unavailable cache"), 0600))
	handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })
	server := httptest.NewServer(authn.Middleware(config)(handler))
	t.Cleanup(server.Close)
	exportRequest(t, server, http.MethodPost, portabilityH.ExportJobsPath, owner, uuid.NewString(), http.StatusServiceUnavailable)
	response, backup := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, owner, nil, "")
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.True(t, json.Valid(backup))
}

func seedExportFixture(t *testing.T, root, subject string) {
	t.Helper()
	key := workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", subject)
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "workspaces", key+".db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	defer db.Close()
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(t.Context(), `
		WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<1000)
		INSERT INTO work_items(id,title,description,remaining_minutes,original_estimate_minutes,created_at,updated_at)
			SELECT 'fixture-work-'||n,'Synthetic work '||n,printf('%0512d',n),45,45,'2026-01-01T12:00:00Z','2026-01-01T12:00:00Z' FROM seq;

		WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<10000)
		INSERT INTO calendar_events(id,title,notes,availability,timezone,all_day,start_date,end_date_exclusive,range_start,range_end,revision,created_at,updated_at)
			SELECT 'fixture-event-'||n,'Synthetic event '||n,printf('%01536d',n),'busy','UTC',1,'2026-01-01','2026-01-02','2026-01-01','2026-01-02',1,
				'2026-01-01T12:00:00Z','2026-01-01T12:00:00Z' FROM seq;

		WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<10000)
		INSERT INTO manual_actuals(id,work_item_id,title,local_date,reported_minutes,certainty,note,created_at)
			SELECT 'fixture-actual-'||n,'fixture-work-'||(1+(n%1000)),'Synthetic actual '||n,'2026-01-01',20,'user_reported_approximate',
				printf('%0512d',n),1767268800 FROM seq;

		INSERT INTO focus_sessions(id,title,mode,state,started_at,active_started_at)
			VALUES('fixture-timer','Synthetic interrupted timer','open','running',1767268800,1767268800);

		INSERT INTO provider_connections(id,provider,display_name,source_kind,status)
			VALUES('fixture-private-provider','fixture','Excluded provider record','fixture','active');`)
	require.NoError(t, err)
	_, err = tx.ExecContext(t.Context(), `INSERT INTO calendar_event_owners(event_id,owner_subject)
		SELECT id,? FROM calendar_events WHERE provider=''`, subject)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}

func inspectExportStream(t *testing.T, input io.Reader) {
	t.Helper()
	decoder := json.NewDecoder(input)
	first, err := decoder.Token()
	require.NoError(t, err)
	require.Equal(t, json.Delim('{'), first)
	version := 0
	counts := map[string]int{}
	for decoder.More() {
		field, err := decoder.Token()
		require.NoError(t, err)
		switch field {
		case "version":
			require.NoError(t, decoder.Decode(&version))
		case "collections":
			start, err := decoder.Token()
			require.NoError(t, err)
			require.Equal(t, json.Delim('{'), start)
			for decoder.More() {
				value, err := decoder.Token()
				require.NoError(t, err)
				collection := value.(string)
				start, err := decoder.Token()
				require.NoError(t, err)
				require.Equal(t, json.Delim('['), start)
				for decoder.More() {
					var row json.RawMessage
					require.NoError(t, decoder.Decode(&row))
					require.False(t, strings.Contains(string(row), "Excluded provider record"))
					if collection == "focus_sessions" {
						require.Contains(t, string(row), `"state":"needs_review"`)
					}
					counts[collection]++
				}
				_, err = decoder.Token()
				require.NoError(t, err)
			}
			_, err = decoder.Token()
			require.NoError(t, err)
		default:
			var ignored json.RawMessage
			require.NoError(t, decoder.Decode(&ignored))
		}
	}
	last, err := decoder.Token()
	require.NoError(t, err)
	require.Equal(t, json.Delim('}'), last)
	require.ErrorIs(t, decoder.Decode(new(any)), io.EOF)
	require.Equal(t, 1, version)
	require.Equal(t, 1000, counts["work_items"])
	require.Equal(t, 10000, counts["calendar_events"])
	require.Equal(t, 10000, counts["manual_actuals"])
	require.Equal(t, 1, counts["focus_sessions"])
	require.NotContains(t, counts, "provider_connections")
}

func exportRequest(t *testing.T, server *httptest.Server, method, path, bearer, command string, status int) portability.ExportJob {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+bearer)
	if command != "" {
		req.Header.Set(portabilityH.ExportKeyHeader, command)
	}
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, status, resp.StatusCode, string(raw))
	var job portability.ExportJob
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusAccepted {
		require.NoError(t, json.Unmarshal(raw, &job))
	}
	return job
}

func exportArtifact(t *testing.T, root, id string) string {
	t.Helper()
	matched := ""
	require.NoError(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Name() == id+".json" {
			matched = path
		}
		return err
	}))
	require.NotEmpty(t, matched)
	return matched
}
