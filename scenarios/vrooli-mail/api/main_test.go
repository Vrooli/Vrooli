package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	draftsH "vrooli-mail/handlers/drafts"
	"vrooli-mail/internal/drafts"
	"vrooli-mail/internal/modules"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/storage/storagetest"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	draftsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts"
	draftsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts/drafts_v1connect"
)

type isolatedDraftGrant struct{}

func (isolatedDraftGrant) CanDraft(context.Context, identity.Principal, string) (bool, error) {
	return true, nil
}

func TestPairedLeaseKeepsAttachmentRPCOffPrimaryStorage(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	ctx := context.Background()
	base := t.TempDir()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(base, "primary.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = ensureScenarioSchemas(ctx, db); err != nil {
		t.Fatal(err)
	}
	primaryRoot := filepath.Join(base, "primary")
	roots := filerouting.New(storage.Paths{DataDir: primaryRoot})
	routing := devrouting.NewService(db, roots)
	repo := drafts.NewSQLRepository(db)
	attachments := drafts.NewRoutedAttachmentStore(repo, roots)
	svc := drafts.Service{Repository: repo, Grants: isolatedDraftGrant{}, Attachments: attachments, AttachmentStorage: attachments}
	_, rawHandler := draftsconnect.NewDraftsServiceHandler(draftsH.Handler{Service: svc})
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "fixture", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}}
	handler := routing.PinnedTestModeMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCtx := identity.WithPrincipal(r.Context(), principal)
		rawHandler.ServeHTTP(w, r.WithContext(handlerCtx))
	}))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := draftsconnect.NewDraftsServiceClient(server.Client(), server.URL)
	upload := func() error {
		req := connect.NewRequest(&draftsv1.UploadAttachmentRequest{AccountId: "account", Filename: "fixture.txt", MediaType: "text/plain", Content: []byte("synthetic")})
		req.Header().Set(apihttp.TestModeHeader, "1")
		_, e := client.UploadAttachment(ctx, req)
		return e
	}
	if err = upload(); err == nil {
		t.Fatal("unleased request accepted")
	}
	_, err = routing.InstallTestPool(ctx, connect.NewRequest(&routingv1.InstallTestPoolRequest{Dsn: filepath.Join(base, "lease.db"), LeaseId: "mail-fixture", EmptyConfig: true}))
	if err != nil {
		t.Fatal(err)
	}
	if err = upload(); err != nil {
		t.Fatalf("leased upload: %v", err)
	}
	var count int
	if err = db.Primary().QueryRowContext(ctx, "SELECT COUNT(*) FROM mail_draft_attachments").Scan(&count); err != nil || count != 0 {
		t.Fatalf("primary metadata changed: %d %v", count, err)
	}
	if _, err = os.Stat(filepath.Join(primaryRoot, "outgoing-attachments")); !os.IsNotExist(err) {
		t.Fatalf("primary files changed: %v", err)
	}
	if stats := roots.LeaseStats(); stats.TestRootWrites != 1 || stats.PrimaryWritesDuringTestMode != 0 {
		t.Fatalf("file writes: %+v", stats)
	}
	if _, err = routing.ClearTestPool(ctx, connect.NewRequest(&routingv1.ClearTestPoolRequest{LeaseId: "mail-fixture"})); err != nil {
		t.Fatal(err)
	}
	if err = upload(); err == nil {
		t.Fatal("request after lease removal accepted")
	}
}

func TestMain(m *testing.M) { os.Exit(storagetest.RunWithIsolatedStorage(m)) }

func testRuntimeDeps(t *testing.T) (runtimeDeps, *[]string, **database.RoutedDB, **sql.DB) {
	t.Helper()
	var order []string
	var scenario string
	var opened *database.RoutedDB
	var primary *sql.DB
	deps := productionRuntimeDeps()
	deps.preflightRun = func(cfg preflight.Config) bool {
		order = append(order, "preflight")
		scenario = cfg.ScenarioName
		if scenario == "" {
			t.Error("preflight scenario name is empty")
		}
		return false
	}
	deps.openDatabase = func(ctx context.Context, cfg database.Config) (*database.RoutedDB, error) {
		order = append(order, "database")
		if cfg.Scenario == "" || cfg.Scenario != scenario || cfg.Driver != database.DriverSQLite {
			t.Errorf("database config = %+v, preflight scenario = %q", cfg, scenario)
		}
		cfg.DSN = filepath.Join(t.TempDir(), "career-desk-test.sqlite")
		var err error
		opened, err = database.Open(ctx, cfg)
		if opened != nil {
			primary = opened.Primary()
		}
		return opened, err
	}
	deps.storageRoots = func() (storage.Paths, error) {
		order = append(order, "storage")
		root := t.TempDir()
		return storage.Paths{ConfigDir: root, DataDir: root, CacheDir: root, LogsDir: root, StateDir: root, TestRunsDir: root}, nil
	}
	deps.authConfig = func(func(string) string) (authn.Config, error) {
		order = append(order, "auth")
		return authn.Config{}, nil
	}
	return deps, &order, &opened, &primary
}

func TestRunStartupSuccessWithoutBindingPort(t *testing.T) {
	deps, order, opened, primary := testRuntimeDeps(t)
	deps.runServer = func(cfg apiserver.Config) error {
		*order = append(*order, "server")
		if cfg.Handler == nil {
			t.Fatal("server handler is nil")
		}
		if cfg.Authentication != nil {
			t.Fatal("disabled test authentication should not be passed to server")
		}
		if cfg.Cleanup == nil {
			t.Fatal("server cleanup callback is nil")
		}
		return cfg.Cleanup(context.Background())
	}

	if err := run(deps); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if want := []string{"preflight", "database", "storage", "auth", "server"}; !equalStrings(*order, want) {
		t.Fatalf("startup order = %v, want %v", *order, want)
	}
	if *opened == nil {
		t.Fatal("database was not opened")
	}
	assertDatabaseClosed(t, *opened, *primary)
}

func TestRunConfiguredAuthenticationWithoutBindingPort(t *testing.T) {
	deps, _, _, _ := testRuntimeDeps(t)
	deps.authConfig = func(func(string) string) (authn.Config, error) {
		return authn.Config{Providers: []authn.Provider{authn.TokenProvider{}}}, nil
	}
	deps.runServer = func(cfg apiserver.Config) error {
		if cfg.Authentication == nil || !cfg.Authentication.Enabled() {
			t.Fatal("configured authentication was not passed to server")
		}
		return cfg.Cleanup(context.Background())
	}
	if err := run(deps); err != nil {
		t.Fatalf("run() error = %v", err)
	}
}

func TestRunPreflightStopsBeforeDatabase(t *testing.T) {
	deps, order, _, _ := testRuntimeDeps(t)
	deps.preflightRun = func(preflight.Config) bool {
		*order = append(*order, "preflight")
		return true
	}
	deps.openDatabase = func(context.Context, database.Config) (*database.RoutedDB, error) {
		t.Fatal("database opened after preflight requested re-exec")
		return nil, nil
	}
	if err := run(deps); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if want := []string{"preflight"}; !equalStrings(*order, want) {
		t.Fatalf("startup order = %v, want %v", *order, want)
	}
}

func TestRunDatabaseOpenError(t *testing.T) {
	deps, order, _, _ := testRuntimeDeps(t)
	wantErr := errors.New("open refused")
	deps.openDatabase = func(context.Context, database.Config) (*database.RoutedDB, error) {
		*order = append(*order, "database")
		return nil, wantErr
	}
	if err := run(deps); !errors.Is(err, wantErr) {
		t.Fatalf("run() error = %v, want wrapped %v", err, wantErr)
	}
	if want := []string{"preflight", "database"}; !equalStrings(*order, want) {
		t.Fatalf("startup order = %v, want %v", *order, want)
	}
}

func TestRunSchemaErrorClosesDatabase(t *testing.T) {
	wantErr := errors.New("schema refused")
	assertFailureClosesDatabase(t, "schema", wantErr)
}

func TestRunStorageErrorClosesDatabase(t *testing.T) {
	wantErr := errors.New("storage refused")
	assertFailureClosesDatabase(t, "storage", wantErr)
}

func TestRunMeasuresErrorClosesDatabase(t *testing.T) {
	wantErr := errors.New("measures refused")
	assertFailureClosesDatabase(t, "measures", wantErr)
}

func TestRunAuthErrorClosesDatabase(t *testing.T) {
	wantErr := errors.New("auth refused")
	assertFailureClosesDatabase(t, "auth", wantErr)
}

func TestRunServerErrorClosesDatabase(t *testing.T) {
	wantErr := errors.New("server refused")
	deps, order, opened, primary := testRuntimeDeps(t)
	deps.runServer = func(apiserver.Config) error {
		*order = append(*order, "server")
		return wantErr
	}
	if err := run(deps); !errors.Is(err, wantErr) {
		t.Fatalf("run() error = %v, want wrapped %v", err, wantErr)
	}
	assertDatabaseClosed(t, *opened, *primary)
}

func assertFailureClosesDatabase(t *testing.T, failure string, wantErr error) {
	t.Helper()
	deps, _, opened, primary := testRuntimeDeps(t)
	switch failure {
	case "schema":
		deps.ensureSchemas = func(context.Context, *database.RoutedDB) error { return wantErr }
	case "storage":
		deps.storageRoots = func() (storage.Paths, error) { return storage.Paths{}, wantErr }
	case "measures":
		deps.measuresHandler = func(*database.RoutedDB) (http.Handler, error) { return nil, wantErr }
	case "auth":
		deps.authConfig = func(func(string) string) (authn.Config, error) { return authn.Config{}, wantErr }
	default:
		t.Fatalf("unknown failure branch %q", failure)
	}
	if err := run(deps); !errors.Is(err, wantErr) {
		t.Fatalf("run() error = %v, want wrapped %v", err, wantErr)
	}
	assertDatabaseClosed(t, *opened, *primary)
}

func assertDatabaseClosed(t *testing.T, db *database.RoutedDB, primary *sql.DB) {
	t.Helper()
	if db == nil {
		t.Fatal("database was not opened")
	}
	if primary == nil {
		t.Fatal("primary database pool was not captured")
	}
	if err := primary.PingContext(context.Background()); err == nil {
		t.Fatal("database remained open after bootstrap failure")
	}
}

func TestScenarioStorageRoots(t *testing.T) {
	paths, err := scenarioStorageRoots()
	if err != nil {
		t.Fatalf("scenarioStorageRoots() error = %v", err)
	}
	for _, class := range []storage.Class{storage.ClassConfig, storage.ClassData, storage.ClassCache, storage.ClassLogs, storage.ClassState, storage.ClassTestRuns} {
		path, err := paths.ForClass(class)
		if err != nil {
			t.Fatalf("ForClass(%q) error = %v", class, err)
		}
		if path == "" {
			t.Errorf("ForClass(%q) returned an empty path", class)
		}
	}
}

func TestEnsureScenarioSchemasAndMeasuresHandler(t *testing.T) {
	tempDSN := filepath.Join(t.TempDir(), "schemas.sqlite")
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: tempDSN})
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	defer db.Close()
	if err := ensureScenarioSchemas(context.Background(), db); err != nil {
		t.Fatalf("ensureScenarioSchemas() error = %v", err)
	}
	if err := ensureScenarioSchemas(context.Background(), db); err != nil {
		t.Fatalf("ensureScenarioSchemas() second call error = %v", err)
	}
	if _, err := notesMeasuresHandler(db); err != nil {
		t.Fatalf("notesMeasuresHandler() error = %v", err)
	}
	if len(modules.AllSchemas()) == 0 {
		t.Fatal("scenario schema registry is empty")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRunErrorMessagesNameStartupStage(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{name: "schema", want: "schema initialization failed"},
		{name: "storage", want: "file storage configuration failed"},
		{name: "measures", want: "measures registry"},
		{name: "auth", want: "authentication configuration failed"},
		{name: "server", want: "server error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps, _, _, _ := testRuntimeDeps(t)
			failing := errors.New(tc.name + " failed")
			switch tc.name {
			case "schema":
				deps.ensureSchemas = func(context.Context, *database.RoutedDB) error { return failing }
			case "storage":
				deps.storageRoots = func() (storage.Paths, error) { return storage.Paths{}, failing }
			case "measures":
				deps.measuresHandler = func(*database.RoutedDB) (http.Handler, error) { return nil, failing }
			case "auth":
				deps.authConfig = func(func(string) string) (authn.Config, error) { return authn.Config{}, failing }
			case "server":
				deps.runServer = func(apiserver.Config) error { return failing }
			}
			err := run(deps)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("run() error = %v, want context %q", err, tc.want)
			}
		})
	}
}

func TestProductionAuthenticationIncludesNativeProvider(t *testing.T) {
	cfg, err := productionRuntimeDeps().authConfig(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cfg.Providers {
		if p.Source() == identity.SourceScenarioAuthenticator {
			return
		}
	}
	t.Fatal("native verified identity provider missing")
}
func TestTestModeRequestRequiresPairedLease(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	deps, _, _, _ := testRuntimeDeps(t)
	deps.runServer = func(cfg apiserver.Config) error {
		req := httptest.NewRequest("GET", "/health", nil)
		req.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
		w := httptest.NewRecorder()
		cfg.Handler.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("test request without lease: %d", w.Code)
		}
		return cfg.Cleanup(context.Background())
	}
	if err := run(deps); err != nil {
		t.Fatal(err)
	}
}
func TestTestPoolReceivesMailSchemas(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(dir, "primary.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = ensureScenarioSchemas(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err = db.InstallTestPool(ctx, filepath.Join(dir, "test.db"), "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRowContext(database.WithTestMode(ctx), `SELECT COUNT(*) FROM mail_send_commands`).Scan(&count); err != nil {
		t.Fatalf("test schema missing: %v", err)
	}
}
