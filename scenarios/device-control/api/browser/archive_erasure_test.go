package browser

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/localhttp"
	policy "github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench"
)

type sampleArchive struct {
	pool  *coredb.RoutedDB
	root  string
	store database.Repository
	owner *retention.Service
}

// Match the archive owner's private-ancestor requirement even when Go uses a
// group-writable parent for t.TempDir.
func syntheticArchiveHome(t *testing.T) string {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "device-control-erasure-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(home)) })
	return home
}

func openArchive(t *testing.T, home string) sampleArchive {
	t.Helper()
	ctx := t.Context()
	initialize := func(ctx context.Context, pool *sql.DB) error {
		if err := coredb.EnsureSchemas(ctx, pool, coredb.SchemaProviderFunc(workbench.Schema)); err != nil {
			return err
		}
		if err := database.Initialize(pool); err != nil {
			return err
		}
		return coredb.EnsureSchemas(ctx, pool, coredb.SchemaProviderFunc(workbench.BrowserRetentionSchema))
	}
	dsn, err := storage.SQLiteDSNAt(filepath.Join(home, "owner.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := coredb.Open(ctx, coredb.Config{Driver: coredb.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, initialize(ctx, db.Primary()))
	db.SetTestPoolInitializer(initialize)
	root := filepath.Join(home, "recordings")
	require.NoError(t, os.MkdirAll(root, 0700))
	log := logrus.New()
	store := database.NewRepository(database.Bind(db, log), log)
	return sampleArchive{pool: db, root: root, store: store, owner: retention.NewService(store, retention.OSFileSystem{}, root, nil)}
}

func (f sampleArchive) seed(t *testing.T, ctx context.Context, id uuid.UUID, files bool) string {
	t.Helper()
	dir := filepath.Join(f.root, id.String())
	wf := uuid.New()
	query := func(stmt string, args ...any) {
		t.Helper()
		_, err := f.pool.ExecContext(ctx, stmt, args...)
		require.NoError(t, err)
	}
	query("INSERT INTO workflows(id,name,folder_path) VALUES(?,?,'/samples')", wf, wf.String())
	query("INSERT OR IGNORE INTO workbench_revisions VALUES('mine','program',1,'Sample','browser',1,'','','{}',1)")
	query("INSERT OR IGNORE INTO workbench_revisions VALUES('mine','device',1,'Android','device',1,'','','{}',1)")
	query("INSERT OR IGNORE INTO workbench_runs(owner,id,program_id,version,device_id,status,started_at) VALUES('mine','independent','device',1,'guest','passed',1)")
	query("INSERT INTO workbench_browser_origins VALUES('mine',?,'program',1)", id)
	query("INSERT INTO workbench_browser_checks VALUES('mine',?,'passed','{}',1)", id)
	query("INSERT INTO workbench_guest_checks VALUES('mine',?,'device',1,'guest',1,'passed','independent')", id)
	query("INSERT INTO executions(id,workflow_id,status,result_path) VALUES(?,?,'completed',?)", id, wf, filepath.Join(dir, "result.json"))
	if files {
		require.NoError(t, os.Mkdir(dir, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "result.json"), []byte("sample-private-content"), 0600))
		manifest := `{"id":"` + uuid.NewString() + `","schema_version":"bas-replay/v1","execution_id":"` + id.String() + `","workflow_id":"` + wf.String() + `","evidence":{"id":"` + uuid.NewString() + `","schema_version":"bas-evidence/v1","execution_id":"` + id.String() + `","artifacts":[]}}`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "evidence.proto.json"), []byte(manifest), 0600))
		writeRoutePurgeInventory(t, dir, id, wf)
	}
	return dir
}

func (f sampleArchive) assertStored(t *testing.T, ctx context.Context, id uuid.UUID, expected int) {
	t.Helper()
	for _, table := range []string{"executions", "workbench_browser_origins", "workbench_browser_checks", "workbench_guest_checks"} {
		column := "execution_id"
		if table == "executions" {
			column = "id"
		}
		var count int
		require.NoError(t, f.pool.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE "+column+"=?", id).Scan(&count))
		require.Equal(t, expected, count, table)
	}
	var records int
	require.NoError(t, f.pool.QueryRowContext(ctx, "SELECT count(*) FROM workbench_runs WHERE id='independent'").Scan(&records))
	require.Equal(t, 1, records)
	require.NoError(t, f.pool.QueryRowContext(ctx, "SELECT count(*) FROM workbench_revisions").Scan(&records))
	require.Equal(t, 2, records)
}

func TestReviewedErasureOwnerSocketAndRoutedPoolIsolation(t *testing.T) {
	ctx := t.Context()
	home := syntheticArchiveHome(t)
	f := openArchive(t, home)
	require.NoError(t, f.pool.InstallTestPool(ctx, filepath.Join(home, "lease.db"), "fixture-lease", 0))
	shadow := coredb.WithTestMode(ctx)
	id := uuid.New()
	dir := f.seed(t, ctx, id, true)
	f.seed(t, shadow, id, false)
	router := chi.NewRouter()
	registerOwnerCleanupRoutes(router.With(privateOwner), f.owner)
	path := "/api/v1/browser/executions/" + id.String()
	for _, suffix := range []string{"/purge-preview", "/purge"} {
		denied := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path+suffix, nil)
		req.Header.Set("X-Surface-Client", "studio")
		router.ServeHTTP(denied, req)
		require.Equal(t, 403, denied.Code)
	}
	namespace := "workbench-erase-" + uuid.NewString()
	listener, err := localhttp.Listen(namespace)
	if errors.Is(err, localhttp.ErrUnsupported) {
		t.Skip(err)
	}
	require.NoError(t, err)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Local transport strips all network credentials. Recreate a delegated
		// request at the server boundary to exercise the private owner guard.
		if r.Header.Get("X-Test-Agent") != "" {
			r.Header.Set("X-Agent-Identity-Token", "sample")
		}
		router.ServeHTTP(w, r)
	})}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() { _ = server.Close(); require.ErrorIs(t, <-done, http.ErrServerClosed) })
	post := func(transport http.RoundTripper, suffix string, body any, agent bool, want int, out any) {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(ctx, "POST", localhttp.BaseURL+path+suffix, bytes.NewReader(raw))
		require.NoError(t, err)
		if agent {
			req.Header.Set("X-Test-Agent", "sample")
		}
		client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
		defer client.CloseIdleConnections()
		res, err := client.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, want, res.StatusCode, string(data))
		require.NotContains(t, string(data), "sample-private-content")
		if out != nil {
			require.NoError(t, json.Unmarshal(data, out))
		}
	}
	browser := localhttp.NewScenarioBrowserTransport(namespace)
	owner := localhttp.NewTransport(namespace, false)
	post(owner, "/purge-preview", nil, true, 403, nil)
	var preview retention.ExactPurgePreview
	post(browser, "/purge-preview", nil, false, 200, &preview)
	require.Equal(t, 3, preview.ArtifactFiles)
	_, err = f.owner.PreviewExactPurge(shadow, id)
	require.Error(t, err)
	_, err = f.owner.PurgeExact(shadow, id, id.String(), preview)
	require.Error(t, err)
	post(owner, "/purge", exactPurgeApplyRequest{uuid.NewString(), preview}, false, 412, nil)
	apply := exactPurgeApplyRequest{id.String(), preview}
	post(browser, "/purge", apply, true, 403, nil)
	f.assertStored(t, ctx, id, 1)
	stop := retention.BeginEvidenceActivity("execution:" + id.String())
	post(browser, "/purge", apply, false, 503, nil)
	stop()
	require.DirExists(t, dir)
	f.assertStored(t, ctx, id, 1)
	var reply struct {
		Deleted bool `json:"deleted"`
	}
	post(browser, "/purge", apply, false, 200, &reply)
	require.True(t, reply.Deleted)
	require.NoDirExists(t, dir)
	f.assertStored(t, ctx, id, 0)
	f.assertStored(t, shadow, id, 1)
	require.NoError(t, f.store.DeleteExecution(shadow, id))
	f.assertStored(t, shadow, id, 0)
	post(owner, "/purge", apply, false, 404, nil)
}

func TestReviewedErasureReconcilesAfterInterruptedCommit(t *testing.T) {
	for _, kind := range []string{"automatic", "exact", "recreated", "changed"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			home := syntheticArchiveHome(t)
			f := openArchive(t, home)
			id, other := uuid.New(), uuid.New()
			dir := f.seed(t, ctx, id, true)
			f.seed(t, ctx, other, false)
			old := time.Now().Add(-24 * time.Hour)
			require.NoError(t, os.Chtimes(dir, old, old))
			_, err := f.pool.ExecContext(ctx, "CREATE TRIGGER refuse_commit BEFORE DELETE ON executions BEGIN SELECT RAISE(ABORT, 'test refusal'); END;")
			require.NoError(t, err)
			budget := policy.Budget{Name: "recordings", MaxAge: time.Hour, MaxBytes: 16 << 20}
			if kind == "exact" {
				preview, err := f.owner.PreviewExactPurge(ctx, id)
				require.NoError(t, err)
				_, err = f.owner.PurgeExact(ctx, id, id.String(), preview)
				require.Error(t, err)
			} else {
				_, err = f.owner.EnforceEvidenceBudget(ctx, "recordings", budget, 0)
				require.Error(t, err)
			}
			f.assertStored(t, ctx, id, 1)
			require.NoDirExists(t, dir)
			_, err = f.pool.ExecContext(ctx, "DROP TRIGGER refuse_commit")
			require.NoError(t, err)
			require.NoError(t, f.pool.Close())
			f = openArchive(t, home)
			want := 0
			if kind == "recreated" {
				want = 1
				require.NoError(t, os.Mkdir(dir, 0700))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "new"), []byte("preserve"), 0600))
			}
			if kind == "changed" {
				want = 1
				_, err = f.pool.ExecContext(ctx, "UPDATE executions SET status='failed' WHERE id=?", id)
				require.NoError(t, err)
			}
			if kind == "exact" {
				preview, err := f.owner.PreviewExactPurge(ctx, id)
				require.NoError(t, err)
				require.Zero(t, preview.ArtifactFiles)
				_, err = f.owner.PurgeExact(ctx, id, id.String(), preview)
				require.NoError(t, err)
			} else {
				_, err = f.owner.EnforceEvidenceBudget(ctx, "recordings", budget, 0)
				require.NoError(t, err)
			}
			f.assertStored(t, ctx, id, want)
			f.assertStored(t, ctx, other, 1)
			if kind == "recreated" {
				require.FileExists(t, filepath.Join(dir, "new"))
			}
			var left int
			require.NoError(t, f.pool.QueryRowContext(ctx, "SELECT count(*) FROM execution_erasures").Scan(&left))
			require.Zero(t, left)
		})
	}
}
