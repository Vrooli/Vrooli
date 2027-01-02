package delivery

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/scheduletest"
	_ "modernc.org/sqlite"
)

type contextCatalogStore struct {
	db  *sql.DB
	ctx context.Context
}

func (s *contextCatalogStore) Query(string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected context-free query")
}
func (s *contextCatalogStore) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	s.ctx = ctx
	return s.db.QueryContext(ctx, query, args...)
}
func (s *contextCatalogStore) QueryRow(string, ...any) *sql.Row { return nil }
func (s *contextCatalogStore) Exec(string, ...any) (sql.Result, error) {
	return nil, errors.New("unexpected exec")
}
func (s *contextCatalogStore) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s.ctx = ctx
	return s.db.ExecContext(ctx, query, args...)
}
func (s *contextCatalogStore) BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error) {
	return nil, errors.New("unexpected transaction")
}

func TestRecordDownloadEventUsesRequestContextAndDomainStore(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &contextCatalogStore{db: db}
	service := NewCatalogService(store)
	ctx := context.WithValue(context.Background(), struct{}{}, "leased-test")
	mock.ExpectExec("INSERT INTO delivery_events").
		WithArgs("download_authorized", "bundle", "desktop", "linux").
		WillReturnResult(sqlmock.NewResult(1, 1))

	if err := service.RecordDownloadEvent(ctx, "bundle", "desktop", "linux", "download_authorized"); err != nil {
		t.Fatalf("record delivery event: %v", err)
	}
	if store.ctx != ctx {
		t.Fatalf("event write context = %v, want request context", store.ctx)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListAppKeysContextUsesRequestContextAndBundleScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &contextCatalogStore{db: db}
	service := NewCatalogService(store)
	ctx := context.WithValue(context.Background(), struct{}{}, "leased-test")
	mock.ExpectQuery("SELECT app_key FROM download_apps WHERE bundle_key = \\$1").
		WithArgs("bundle").WillReturnRows(sqlmock.NewRows([]string{"app_key"}).AddRow("desktop").AddRow("mobile"))

	keys, err := service.ListAppKeysContext(ctx, "bundle")
	if err != nil {
		t.Fatal(err)
	}
	if store.ctx != ctx {
		t.Fatalf("catalog key context = %v, want request context", store.ctx)
	}
	if len(keys) != 2 || keys[0] != "desktop" || keys[1] != "mobile" {
		t.Fatalf("app keys = %#v", keys)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetAssetByIDContextUsesExactCatalogIdentityAndRequestPool(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &contextCatalogStore{db: db}
	service := NewCatalogService(store)
	ctx := context.WithValue(context.Background(), struct{}{}, "leased-test")
	mock.ExpectQuery("SELECT id, bundle_key, app_key, platform").
		WithArgs(int64(42), "bundle", "desktop", "linux").
		WillReturnRows(sqlmock.NewRows([]string{"id", "bundle_key", "app_key", "platform", "artifact_url", "artifact_source", "artifact_id", "release_version", "release_notes", "checksum", "requires_entitlement", "metadata"}).
			AddRow(42, "bundle", "desktop", "linux", "/downloads/desktop", "direct", nil, "1.0.0", "", "sha256:test", false, nil))

	asset, err := service.GetAssetByIDContext(ctx, "bundle", "desktop", "linux", 42)
	if err != nil || asset == nil || asset.ID != 42 || asset.Platform != "linux" {
		t.Fatalf("exact catalog lookup = %+v, error = %v", asset, err)
	}
	if store.ctx != ctx {
		t.Fatalf("catalog lookup context = %v, want request context", store.ctx)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetAssetByIDContextDoesNotFallbackOnIdentityMismatch(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewCatalogService(&contextCatalogStore{db: db})
	mock.ExpectQuery("SELECT id, bundle_key, app_key, platform").
		WithArgs(int64(42), "bundle", "desktop", "linux").
		WillReturnRows(sqlmock.NewRows([]string{"id", "bundle_key", "app_key", "platform", "artifact_url", "artifact_source", "artifact_id", "release_version", "release_notes", "checksum", "requires_entitlement", "metadata"}))

	if _, err := service.GetAssetByIDContext(context.Background(), "bundle", "desktop", "linux", 42); !errors.Is(err, ErrAssetNotFound) {
		t.Fatalf("mismatched exact row error = %v, want ErrAssetNotFound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func openDeliveryRoutedDB(t *testing.T) (*database.RoutedDB, *scheduletest.FakeClock) {
	t.Helper()
	clock := scheduletest.New(time.Date(2026, 9, 15, 12, 0, 0, 0, time.UTC))
	db, err := database.OpenWithClock(context.Background(), database.Config{
		Driver: database.DriverSQLite,
		DSN:    filepath.Join(t.TempDir(), "primary.db"),
	}, clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, clock
}

func createDeliveryAssetTable(t *testing.T, db *sql.DB, assetID int64, url string) {
	t.Helper()
	_, err := db.Exec(`CREATE TABLE download_assets (
		id INTEGER PRIMARY KEY, bundle_key TEXT NOT NULL, app_key TEXT NOT NULL,
		platform TEXT NOT NULL, artifact_url TEXT, artifact_source TEXT,
		artifact_id INTEGER, release_version TEXT, release_notes TEXT,
		checksum TEXT, requires_entitlement BOOLEAN, metadata BLOB,variant_key TEXT DEFAULT 'default',display_order INTEGER
	);
	CREATE TABLE download_channel_heads(bundle_key TEXT,app_key TEXT,variant_key TEXT,artifact_set TEXT);
	CREATE TABLE download_channel_halts(bundle_key TEXT,app_key TEXT,variant_key TEXT,halted BOOLEAN);
	CREATE TABLE download_artifacts(id INTEGER,bundle_key TEXT,app_key TEXT,platform TEXT,original_filename TEXT,size_bytes INTEGER)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO download_assets
		(id, bundle_key, app_key, platform, artifact_url, artifact_source, release_version, release_notes, checksum, requires_entitlement)
		VALUES (?, ?, ?, ?, ?, 'direct', '1.0.0', '', 'checksum', FALSE)`,
		assetID, "business-suite", "web-console", "linux", url)
	if err != nil {
		t.Fatal(err)
	}
}

func TestGetAssetContextUsesLeasedCatalogAndNeverFallsBack(t *testing.T) {
	db, clock := openDeliveryRoutedDB(t)
	createDeliveryAssetTable(t, db.Primary(), 1, "https://primary.example/asset")
	testPath := filepath.Join(t.TempDir(), "test.db")
	testDB, err := sql.Open("sqlite", testPath)
	if err != nil {
		t.Fatal(err)
	}
	createDeliveryAssetTable(t, testDB, 2, "https://leased.example/asset")
	_ = testDB.Close()
	if err := db.InstallTestPool(context.Background(), testPath, "delivery-lease", time.Minute); err != nil {
		t.Fatal(err)
	}

	service := NewCatalogService(NewRoutedCatalogStore(db))
	ctx := database.WithTestMode(context.Background())
	asset, err := service.GetAssetContext(ctx, "business-suite", "web-console", "linux")
	if err != nil || asset == nil || asset.ID != 2 || asset.ArtifactURL != "https://leased.example/asset" {
		t.Fatalf("leased asset = %+v, error = %v", asset, err)
	}

	clock.Advance(2 * time.Minute)
	if _, err := service.GetAssetContext(ctx, "business-suite", "web-console", "linux"); err == nil {
		t.Fatal("expired lease returned an asset instead of failing closed")
	}
	if got := db.LeaseStats().PrimaryDuringTestModeRequests; got != 0 {
		t.Fatalf("strict catalog lookup fell through to primary: %d requests", got)
	}
}

func TestGetAssetContextMissingLeaseDoesNotReadPrimary(t *testing.T) {
	db, _ := openDeliveryRoutedDB(t)
	createDeliveryAssetTable(t, db.Primary(), 1, "https://primary.example/asset")
	service := NewCatalogService(NewRoutedCatalogStore(db))
	if _, err := service.GetAssetContext(database.WithTestMode(context.Background()), "business-suite", "web-console", "linux"); err == nil {
		t.Fatal("missing lease returned the primary asset")
	}
	if got := db.LeaseStats().PrimaryDuringTestModeRequests; got != 0 {
		t.Fatalf("missing lease reached primary: %d requests", got)
	}
}

func TestPublicCatalogOnlyServesOpenStableHead(t *testing.T) {
	db, _ := openDeliveryRoutedDB(t)
	createDeliveryAssetTable(t, db.Primary(), 2, "https://example.invalid/stable")
	s := NewCatalogService(NewRoutedCatalogStore(db))
	run := func(stmt string) {
		t.Helper()
		if _, err := db.Primary().Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO download_assets(id,bundle_key,app_key,platform,variant_key,artifact_url,artifact_source,release_version,requires_entitlement) VALUES (1,'business-suite','web-console','linux','beta','beta','direct','2',false)`)
	check := func(visible bool) {
		t.Helper()
		list, err := s.ListAssets("business-suite")
		if err != nil || (visible && (len(list) != 1 || list[0].ID != 2)) || (!visible && len(list) != 0) {
			t.Fatalf("visible %v list %+v err %v", visible, list, err)
		}
		asset, err := s.GetAsset("business-suite", "web-console", "linux")
		if visible && (err != nil || asset.ID != 2) || !visible && !errors.Is(err, ErrAssetNotFound) {
			t.Fatalf("visible %v selected %+v err %v", visible, asset, err)
		}
		for _, id := range []int64{1, 2} {
			_, err := s.GetAssetByIDContext(t.Context(), "business-suite", "web-console", "linux", id)
			if id == 2 && visible {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, ErrAssetNotFound) {
				t.Fatalf("unexpected access to %d: %v", id, err)
			}
		}
	}
	check(true)
	run(`INSERT INTO download_channel_halts VALUES ('business-suite','web-console','default',true)`)
	check(false)
	run(`UPDATE download_channel_halts SET halted=false`)
	check(true)
	run(`INSERT INTO download_channel_heads VALUES ('business-suite','web-console','default','{"linux":32}')`)
	check(false)
	run(`UPDATE download_assets SET artifact_id=32, artifact_source='managed' WHERE id=2`)
	check(true)
}
