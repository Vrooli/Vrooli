package live_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/livechange"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	profilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	profileconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile/profile_v1connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
	_ "modernc.org/sqlite"

	liveH "nutrition-planner/handlers/live"
	profileH "nutrition-planner/handlers/profile"
	workspaceH "nutrition-planner/handlers/workspace"
	internalEntitlements "nutrition-planner/internal/entitlements"
	internalJobs "nutrition-planner/internal/jobs"
	"nutrition-planner/internal/liveupdates"
	"nutrition-planner/internal/modules"
	"nutrition-planner/internal/plannerlink"
	internalPortability "nutrition-planner/internal/portability"
	internalProfile "nutrition-planner/internal/profile"
	internalRecipe "nutrition-planner/internal/recipe"
	"nutrition-planner/internal/server"
	"nutrition-planner/internal/workspace"
)

type signaledWorkspaces struct {
	workspace.Service
	reads chan struct{}
}

func (s *signaledWorkspaces) List(ctx context.Context, owner string) ([]workspace.Workspace, error) {
	select {
	case s.reads <- struct{}{}:
	default:
	}
	return s.Service.List(ctx, owner)
}

type liveFixture struct {
	db         *database.RoutedDB
	server     *httptest.Server
	workspaces workspaceconnect.WorkspaceServiceClient
	profiles   profileconnect.ProfileServiceClient
	live       livechangev1connect.ChangeFeedServiceClient
	reads      chan struct{}
}

func newLiveClient(server *httptest.Server) livechangev1connect.ChangeFeedServiceClient {
	return livechangev1connect.NewChangeFeedServiceClient(&http.Client{Timeout: 12 * time.Second}, server.URL)
}

type testModeTransport struct{ base http.RoundTripper }

func (t testModeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.Header.Set("X-Vrooli-Test-Mode", "1")
	return t.base.RoundTrip(copy)
}

func newTestModeLiveClient(server *httptest.Server) livechangev1connect.ChangeFeedServiceClient {
	base := server.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	return livechangev1connect.NewChangeFeedServiceClient(&http.Client{
		Timeout: 12 * time.Second, Transport: testModeTransport{base: base},
	}, server.URL)
}

func newLiveFixture(t *testing.T) *liveFixture {
	t.Helper()
	return newLiveFixtureWithConns(t, 4)
}

func newLiveFixtureWithConns(t *testing.T, maxOpenConns int) *liveFixture {
	t.Helper()
	ctx := context.Background()
	clock := schedule.System()
	path := filepath.Join(t.TempDir(), "live.sqlite")
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := database.Open(ctx, database.Config{
		Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: maxOpenConns, MaxIdleConns: maxOpenConns,
	})
	require.NoError(t, err)
	require.NoError(t, modules.InitializeDatabase(ctx, db))
	t.Cleanup(func() { _ = db.Close() })

	repo := workspace.NewSQLiteRepository(db, clock)
	local, err := workspace.NewLocalService(ctx, repo)
	require.NoError(t, err)
	signaled := &signaledWorkspaces{Service: local, reads: make(chan struct{}, 256)}
	profiles := internalProfile.NewService(internalProfile.NewSQLiteRepository(db, clock))
	recipes := internalRecipe.NewService(internalRecipe.NewSQLiteRepository(db, clock))

	app := server.New(server.Deps{Clock: clock},
		workspaceH.ModuleWithService(signaled, profiles, log.Default()),
		profileH.ModuleWithServices(profiles, signaled, recipes, log.Default()),
		liveH.Module(db, signaled),
	)
	httpServer := httptest.NewServer(app.Handler())
	t.Cleanup(httpServer.Close)
	return &liveFixture{
		db:         db,
		server:     httpServer,
		workspaces: workspaceconnect.NewWorkspaceServiceClient(httpServer.Client(), httpServer.URL),
		profiles:   profileconnect.NewProfileServiceClient(httpServer.Client(), httpServer.URL),
		live:       newLiveClient(httpServer),
		reads:      signaled.reads,
	}
}

func (f *liveFixture) createWorkspace(t *testing.T, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	created, err := f.workspaces.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{Name: name}))
	require.NoError(t, err)
	return created.Msg.Workspace.Id
}

func (f *liveFixture) saveDraft(t *testing.T, workspaceID, draft string, expected int64) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	saved, err := f.profiles.SaveProfileDraft(ctx, connect.NewRequest(&profilev1.SaveProfileDraftRequest{
		WorkspaceId: workspaceID, DraftJson: draft, ExpectedRevision: &expected,
	}))
	require.NoError(t, err)
	return saved.Msg.Profile.Revision
}

func (f *liveFixture) drainReads() {
	for {
		select {
		case <-f.reads:
		default:
			return
		}
	}
}

func (f *liveFixture) waitReads(t *testing.T, count int) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for i := 0; i < count; i++ {
		select {
		case <-f.reads:
		case <-deadline:
			t.Fatalf("live handler did not begin polling (%d/%d reads)", i, count)
		}
	}
}

func watchCursor(ctx context.Context, client livechangev1connect.ChangeFeedServiceClient, after string) (string, error) {
	response, err := client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: after}))
	if err != nil {
		return "", err
	}
	if response.Msg.GetCursor() == "" {
		return "", connect.NewError(connect.CodeInternal, errors.New("live change returned empty cursor"))
	}
	return response.Msg.GetCursor(), nil
}

type waitResult struct {
	cursor  string
	elapsed time.Duration
	err     error
}

func startWaiter(ctx context.Context, client livechangev1connect.ChangeFeedServiceClient, after string) <-chan waitResult {
	out := make(chan waitResult, 1)
	go func() {
		started := time.Now()
		cursor, err := watchCursor(ctx, client, after)
		out <- waitResult{cursor: cursor, elapsed: time.Since(started), err: err}
	}()
	return out
}

func assertNoWaiterReturned(t *testing.T, waiters []<-chan waitResult) {
	t.Helper()
	for i, waiter := range waiters {
		select {
		case result := <-waiter:
			t.Fatalf("waiter %d returned before the write: %+v", i, result)
		default:
		}
	}
}

func awaitWaiters(t *testing.T, waiters []<-chan waitResult) []waitResult {
	t.Helper()
	results := make([]waitResult, len(waiters))
	for i, waiter := range waiters {
		select {
		case result := <-waiter:
			require.NoError(t, result.err)
			results[i] = result
		case <-time.After(4 * time.Second):
			t.Fatalf("waiter %d did not return after the write", i)
		}
	}
	return results
}

func TestTwoConcurrentAPIClientsWaitWriteAndReconnect(t *testing.T) {
	f := newLiveFixture(t)
	workspaceID := f.createWorkspace(t, "Live kitchen")
	client := f.live

	initial, err := watchCursor(context.Background(), client, "")
	require.NoError(t, err)

	// Two independent HTTP clients hold the same cursor. Reading the active
	// workspace and cursor must not itself wake anyone.
	f.drainReads()
	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel1()
	waiters := []<-chan waitResult{
		startWaiter(ctx1, f.live, initial),
		startWaiter(ctx1, f.live, initial),
	}
	f.waitReads(t, 2)
	time.Sleep(60 * time.Millisecond)
	assertNoWaiterReturned(t, waiters)
	f.saveDraft(t, workspaceID, `{"live":1}`, 0)

	first := awaitWaiters(t, waiters)
	require.Equal(t, first[0].cursor, first[1].cursor)
	require.NotEqual(t, initial, first[0].cursor)
	require.GreaterOrEqual(t, first[0].elapsed, 40*time.Millisecond, "long poll returned before the committed API write")
	require.GreaterOrEqual(t, first[1].elapsed, 40*time.Millisecond, "long poll returned before the committed API write")

	// Reconnect both clients with the cursor they observed. A second API write
	// must wake both reconnected clients while preserving isolation between
	// connections.
	reconnected := first[0].cursor
	f.drainReads()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	waiters = []<-chan waitResult{
		startWaiter(ctx2, f.live, reconnected),
		startWaiter(ctx2, f.live, reconnected),
	}
	f.waitReads(t, 2)
	time.Sleep(60 * time.Millisecond)
	assertNoWaiterReturned(t, waiters)
	f.saveDraft(t, workspaceID, `{"live":2}`, 1)

	second := awaitWaiters(t, waiters)
	require.Equal(t, second[0].cursor, second[1].cursor)
	require.NotEqual(t, reconnected, second[0].cursor)
}

func TestLongPollDoesNotStarveSingleConnectionWriter(t *testing.T) {
	f := newLiveFixtureWithConns(t, 1)
	workspaceID := f.createWorkspace(t, "Single connection kitchen")
	client := f.live
	initial, err := watchCursor(context.Background(), client, "")
	require.NoError(t, err)

	f.drainReads()
	waitCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	waiter := startWaiter(waitCtx, f.live, initial)
	f.waitReads(t, 1)
	time.Sleep(60 * time.Millisecond)
	assertNoWaiterReturned(t, []<-chan waitResult{waiter})

	writeCtx, writeCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer writeCancel()
	saved, err := f.profiles.SaveProfileDraft(writeCtx, connect.NewRequest(&profilev1.SaveProfileDraftRequest{
		WorkspaceId: workspaceID, DraftJson: `{"single":true}`, ExpectedRevision: new(int64),
	}))
	require.NoError(t, err, "long poll must not hold the only SQLite connection while waiting")
	require.EqualValues(t, 1, saved.Msg.Profile.Revision)
	result := awaitWaiters(t, []<-chan waitResult{waiter})[0]
	require.NotEqual(t, initial, result.cursor)
}

func TestLiveChangesIgnoreBookkeepingTrackBackgroundAndSurviveRestore(t *testing.T) {
	ctx := context.Background()
	f := newLiveFixture(t)
	workspaceID := f.createWorkspace(t, "Restore kitchen")
	client := f.live
	f.saveDraft(t, workspaceID, `{"live":1}`, 0)

	current, err := watchCursor(ctx, client, "")
	require.NoError(t, err)

	// Access/quota initialization and planner connection attempts are
	// bookkeeping, not domain changes: reading or retrying must not wake
	// connected clients or create a refetch loop.
	_, err = internalEntitlements.NewSQLiteRepository(f.db).Get(ctx, workspaceID)
	require.NoError(t, err)
	require.NoError(t, plannerlink.NewStore(f.db).SaveConnection(ctx, workspaceID, plannerlink.Connection{LastAttemptAt: time.Now().UTC()}))
	unchanged, err := watchCursor(ctx, client, "")
	require.NoError(t, err)
	require.Equal(t, current, unchanged)
	require.NotEmpty(t, liveupdates.IncludedTables())
	require.NotEmpty(t, liveupdates.ExcludedTables())

	// A background worker committing a weekly draft advances the cursor.
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	store := internalJobs.NewWeeklyStore(f.db)
	require.NoError(t, store.SaveSchedule(ctx, internalJobs.WeeklySchedule{
		WorkspaceID: workspaceID, Enabled: true, Weekday: now.Weekday(), LocalTime: "00:00",
		Timezone: "UTC", StartsOn: now.AddDate(0, 0, -7).Format(time.DateOnly),
	}, now))
	current, err = watchCursor(ctx, client, "")
	require.NoError(t, err)

	f.drainReads()
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	waiter := startWaiter(waitCtx, f.live, current)
	f.waitReads(t, 1)
	time.Sleep(60 * time.Millisecond)
	assertNoWaiterReturned(t, []<-chan waitResult{waiter})
	require.NoError(t, store.RunDue(ctx, now, func(context.Context, string, []string) (string, int64, error) {
		return `{"occurrences":[]}`, 0, nil
	}))
	background := awaitWaiters(t, []<-chan waitResult{waiter})[0]
	require.NotEqual(t, current, background.cursor)

	// An offline agent writing directly to the shared workspace database is
	// observed without going through an HTTP write route.
	current = background.cursor
	f.drainReads()
	waitCtx2, cancel2 := context.WithTimeout(ctx, 5*time.Second)
	defer cancel2()
	waiter = startWaiter(waitCtx2, f.live, current)
	f.waitReads(t, 1)
	time.Sleep(60 * time.Millisecond)
	assertNoWaiterReturned(t, []<-chan waitResult{waiter})
	_, err = f.db.ExecContext(ctx, `UPDATE profiles SET draft_json=? WHERE workspace_id=?`, `{"offline":true}`, workspaceID)
	require.NoError(t, err)
	offline := awaitWaiters(t, []<-chan waitResult{waiter})[0]
	require.NotEqual(t, current, offline.cursor)

	// Restoring a workspace replaces domain rows and updates the workspace
	// revision. The restore must advance the cursor, and triggers must still
	// observe later API writes after the restore transaction commits.
	content, err := internalPortability.Workspace(internalPortability.WorkspaceSnapshot{ID: workspaceID, Name: "Restored kitchen", Revision: 2})
	require.NoError(t, err)
	var envelope internalPortability.Export
	require.NoError(t, json.Unmarshal(content, &envelope))
	current = offline.cursor
	f.drainReads()
	waitCtx3, cancel3 := context.WithTimeout(ctx, 5*time.Second)
	defer cancel3()
	waiter = startWaiter(waitCtx3, f.live, current)
	f.waitReads(t, 1)
	time.Sleep(60 * time.Millisecond)
	assertNoWaiterReturned(t, []<-chan waitResult{waiter})
	restored, err := internalPortability.NewSQLiteRestorer(f.db, schedule.System()).ApplyWorkspace(ctx, workspaceID, 1, "live-restore", envelope)
	require.NoError(t, err)
	require.EqualValues(t, 2, restored.WorkspaceRevision)
	afterRestore := awaitWaiters(t, []<-chan waitResult{waiter})[0]
	require.NotEqual(t, current, afterRestore.cursor)

	f.drainReads()
	waitCtx4, cancel4 := context.WithTimeout(ctx, 5*time.Second)
	defer cancel4()
	waiter = startWaiter(waitCtx4, f.live, afterRestore.cursor)
	f.waitReads(t, 1)
	time.Sleep(60 * time.Millisecond)
	assertNoWaiterReturned(t, []<-chan waitResult{waiter})
	f.saveDraft(t, workspaceID, `{"afterRestore":true}`, 0)
	afterPostRestoreWrite := awaitWaiters(t, []<-chan waitResult{waiter})[0]
	require.NotEqual(t, afterRestore.cursor, afterPostRestoreWrite.cursor)
	_, err = livechange.SQLiteCursor(ctx, f.db.Primary())
	require.NoError(t, err)
}

func TestGeneratedConnectReplacedLegacyGETAndPreservesScope(t *testing.T) {
	f := newLiveFixture(t)
	f.createWorkspace(t, "Ingress kitchen")
	initial, err := watchCursor(context.Background(), f.live, "")
	require.NoError(t, err)

	response, err := f.server.Client().Get(f.server.URL + "/api/v1/live/changes?after=old")
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusNotFound, response.StatusCode, "legacy GET live-change route must not be mounted")

	authorized := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "unrelated-caller", Verified: true,
	})
	same, err := watchCursor(authorized, f.live, "")
	require.NoError(t, err)
	require.Equal(t, initial, same, "caller identity must not select or deny the local dataset scope")
}

func TestLongPollHeartbeatDoesNotAdvanceCursor(t *testing.T) {
	f := newLiveFixture(t)
	workspaceID := f.createWorkspace(t, "Heartbeat kitchen")
	f.saveDraft(t, workspaceID, `{"heartbeat":1}`, 0)
	initial, err := watchCursor(context.Background(), f.live, "")
	require.NoError(t, err)

	f.drainReads()
	ctx, cancel := context.WithCancel(context.Background())
	waiter := startWaiter(ctx, f.live, initial)
	f.waitReads(t, 2)
	cancel()
	select {
	case result := <-waiter:
		require.Error(t, result.err, "cancelled long poll must not report a successful cursor")
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled long poll did not return")
	}
	after, err := watchCursor(context.Background(), f.live, "")
	require.NoError(t, err)
	require.Equal(t, initial, after, "polling/heartbeat reads must not commit domain changes")
}

func TestLeasedStorageDoesNotDiscloseAcrossDatasets(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	ctx := context.Background()
	clock := schedule.System()
	primaryDSN, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "primary.sqlite"), storage.SQLiteTuning{})
	require.NoError(t, err)
	leaseDSN, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "lease.sqlite"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := database.Open(ctx, database.Config{
		Driver: database.DriverSQLite, TestDriver: database.DriverSQLite, DSN: primaryDSN, MaxOpenConns: 4, MaxIdleConns: 4,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, modules.InitializeDatabase(ctx, db))
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		return modules.InitializeDatabase(ctx, pool)
	})
	require.NoError(t, db.InstallTestPool(ctx, leaseDSN, "live-lease", time.Minute))

	repo := workspace.NewSQLiteRepository(db, clock)
	local, err := workspace.NewLocalService(ctx, repo)
	require.NoError(t, err)
	signaled := &signaledWorkspaces{Service: local, reads: make(chan struct{}, 256)}
	profiles := internalProfile.NewService(internalProfile.NewSQLiteRepository(db, clock))
	recipes := internalRecipe.NewService(internalRecipe.NewSQLiteRepository(db, clock))
	app := server.New(server.Deps{Clock: clock},
		workspaceH.ModuleWithService(signaled, profiles, log.Default()),
		profileH.ModuleWithServices(profiles, signaled, recipes, log.Default()),
		liveH.Module(db, signaled),
	)
	httpServer := httptest.NewServer(apihttp.TestModeMiddleware(app.Handler()))
	t.Cleanup(httpServer.Close)

	primaryWorkspaces := workspaceconnect.NewWorkspaceServiceClient(httpServer.Client(), httpServer.URL)
	primaryProfiles := profileconnect.NewProfileServiceClient(httpServer.Client(), httpServer.URL)
	leasedHTTP := &http.Client{Timeout: 12 * time.Second, Transport: testModeTransport{base: httpServer.Client().Transport}}
	leasedWorkspaces := workspaceconnect.NewWorkspaceServiceClient(leasedHTTP, httpServer.URL)
	primaryLive, leasedLive := newLiveClient(httpServer), newTestModeLiveClient(httpServer)

	primaryCreated, err := primaryWorkspaces.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{Name: "Primary"}))
	require.NoError(t, err)
	primaryID := primaryCreated.Msg.Workspace.Id
	leasedCreated, err := leasedWorkspaces.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{Name: "Leased"}))
	require.NoError(t, err)
	leasedID := leasedCreated.Msg.Workspace.Id

	primaryCursor, err := watchCursor(ctx, primaryLive, "")
	require.NoError(t, err)
	leaseCursor, err := watchCursor(ctx, leasedLive, "")
	require.NoError(t, err)
	require.NotEqual(t, primaryCursor, leaseCursor, "leased workspace cursor must not equal primary cursor")

	zero := int64(0)
	_, err = primaryProfiles.SaveProfileDraft(ctx, connect.NewRequest(&profilev1.SaveProfileDraftRequest{
		WorkspaceId: primaryID, DraftJson: `{"primary":1}`, ExpectedRevision: &zero,
	}))
	require.NoError(t, err)
	nextPrimary, err := watchCursor(ctx, primaryLive, "")
	require.NoError(t, err)
	require.NotEqual(t, primaryCursor, nextPrimary)

	// A primary write must not advance leased storage, and a cursor from one
	// dataset must be replaced by the caller's own dataset cursor rather than
	// disclosing the other store's revision.
	stillLease, err := watchCursor(ctx, leasedLive, "")
	require.NoError(t, err)
	require.Equal(t, leaseCursor, stillLease)
	fromLeaseCursor, err := leasedLive.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: nextPrimary}))
	require.NoError(t, err)
	require.Equal(t, leaseCursor, fromLeaseCursor.Msg.Cursor)
	fromPrimaryCursor, err := primaryLive.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: leaseCursor}))
	require.NoError(t, err)
	require.Equal(t, nextPrimary, fromPrimaryCursor.Msg.Cursor)

	// Leased write advances only leased storage.
	leasedProfiles := profileconnect.NewProfileServiceClient(leasedHTTP, httpServer.URL)
	_, err = leasedProfiles.SaveProfileDraft(ctx, connect.NewRequest(&profilev1.SaveProfileDraftRequest{
		WorkspaceId: leasedID, DraftJson: `{"leased":1}`, ExpectedRevision: &zero,
	}))
	require.NoError(t, err)
	nextLease, err := watchCursor(ctx, leasedLive, "")
	require.NoError(t, err)
	require.NotEqual(t, leaseCursor, nextLease)
	require.NotEqual(t, nextPrimary, nextLease)
	primaryUnchanged, err := watchCursor(ctx, primaryLive, "")
	require.NoError(t, err)
	require.Equal(t, nextPrimary, primaryUnchanged)
}
