package assistance

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/databasetest"
	"nutrition-planner/internal/jobs"
)

func TestImportImageBlobStorageAndLegacyMigration(t *testing.T) {
	db := databasetest.NewSQLite(t)
	_, err := db.Exec(`CREATE TABLE meal_capture_imports (
		id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, source_kind TEXT NOT NULL, source_name TEXT NOT NULL,
		source_text TEXT NOT NULL, source_image BLOB NOT NULL DEFAULT X'', state TEXT NOT NULL,
		attempts INTEGER NOT NULL DEFAULT 0, lease_until_unix INTEGER NOT NULL DEFAULT 0,
		result_json TEXT NOT NULL DEFAULT '{}', error_code TEXT NOT NULL DEFAULT '')`)
	require.NoError(t, err)
	files := blobstore.NewFilesystemBlobStore(t.TempDir())
	ctx := context.Background()
	image := []byte("retained recipe image")

	// Simulate a database created before source_image_key existed.
	_, err = db.Exec(`INSERT INTO meal_capture_imports(id,workspace_id,source_kind,source_name,source_text,source_image,state)
		VALUES('legacy','local','image','dish.png','',?,'queued')`, image)
	require.NoError(t, err)
	require.NoError(t, MigrateLegacyImportImages(ctx, db, files))
	require.NoError(t, MigrateLegacyImportImages(ctx, db, files), "startup migration is repeatable")
	var legacy []byte
	var key string
	require.NoError(t, db.QueryRow(`SELECT source_image,source_image_key FROM meal_capture_imports WHERE id='legacy'`).Scan(&legacy, &key))
	require.Empty(t, legacy)
	require.NotEmpty(t, key)

	repo := NewSQLiteImportRepository(db, files)
	job, err := repo.Get(ctx, "local", "legacy")
	require.NoError(t, err)
	require.Equal(t, image, job.Source.Image)
	require.Equal(t, jobs.Queued, job.State)

	staged, err := repo.Stage(ctx, ImportJob{ID: "new", WorkspaceID: "local", Source: ImportSource{Kind: "image", Name: "dish.png", Image: image}})
	require.NoError(t, err)
	require.Equal(t, image, staged.Source.Image)
	var stored []byte
	require.NoError(t, db.QueryRow(`SELECT source_image FROM meal_capture_imports WHERE id='new'`).Scan(&stored))
	require.Empty(t, stored, "new image bytes never enter SQLite")
}
