package research

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
)

type researchRoundTripper func(*http.Request) (*http.Response, error)

func (f researchRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func testResearchDSN(t *testing.T, filename string) string {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), filename), storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	return dsn
}

func openTestResearchService(t *testing.T, dsn string, checker Checker, clock schedule.NowSource) (*Service, *database.RoutedDB) {
	t.Helper()
	db, err := database.Open(t.Context(), database.Config{
		Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.EnsureSchemas(t.Context(), db.Primary(), database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	return NewService(NewSQLiteRepository(db), checker, clock), db
}

func newTestResearchService(t *testing.T, checker Checker, clock schedule.NowSource) *Service {
	t.Helper()
	service, _ := openTestResearchService(t, testResearchDSN(t, "research.db"), checker, clock)
	return service
}
