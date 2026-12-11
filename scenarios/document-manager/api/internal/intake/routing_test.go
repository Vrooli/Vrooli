package intake_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"document-manager/internal/intake"
	_ "modernc.org/sqlite"
)

func TestIngestRoutesDatabaseAndFilesTogether(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(dir, "primary.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InstallTestPool(ctx, filepath.Join(dir, "test.db"), "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	testCtx := database.WithTestMode(ctx)
	schema := `CREATE TABLE documents (id TEXT PRIMARY KEY, content_sha256 TEXT UNIQUE, source_name TEXT, detected_mime TEXT, pdf_type TEXT, pdf_confidence REAL, privacy_class TEXT, created_at TEXT)`
	for _, c := range []context.Context{ctx, testCtx} {
		if _, err := db.ExecContext(c, schema); err != nil {
			t.Fatal(err)
		}
	}
	primary := storage.Paths{DataDir: filepath.Join(dir, "primary-files")}
	isolated := storage.Paths{DataDir: filepath.Join(dir, "test-files")}
	roots := filerouting.New(primary)
	if err := roots.InstallTestRoots(isolated, "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	svc := intake.NewService(intake.NewSQLiteRepository(db), intake.RoutedFileStore{Roots: roots}, nil)
	doc, _, err := svc.Ingest(testCtx, intake.IngestInput{Content: []byte("isolated document"), SourceName: "test.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(testCtx, doc.ID); err != nil {
		t.Fatalf("test document missing: %v", err)
	}
	if _, err := svc.Get(ctx, doc.ID); err == nil {
		t.Fatal("test document reached primary database")
	}
	if data, err := os.ReadFile(filepath.Join(isolated.DataDir, "documents", doc.ContentSHA256)); err != nil || string(data) != "isolated document" {
		t.Fatalf("test file = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(primary.DataDir, "documents", doc.ContentSHA256)); !os.IsNotExist(err) {
		t.Fatalf("test file reached primary store: %v", err)
	}
}
