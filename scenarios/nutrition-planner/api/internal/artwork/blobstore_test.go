package artwork

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"nutrition-planner/internal/workspace"
)

func artworkStorageDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(workspace.Schema), database.SchemaProviderFunc(Schema)))
	_, err := db.ExecContext(ctx, `INSERT INTO workspaces (id,name,owner_subject,created_at,updated_at) VALUES ('home','Home',?,'0','0')`, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	return db
}

func insertStoredArtwork(t *testing.T, db *sql.DB, content []byte, hash string) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), `INSERT INTO artwork_jobs
		(id,workspace_id,fingerprint,recipe_id,recipe_revision,recipe_revision_created_at,recipe_name,kind,appearance,prompt,model_id,provider_url,state,expires_at,created_at,maximum_provider_charge_cents,content_hash,content_type,width,height,content)
		VALUES ('job','home','fp','recipe',1,'0','Meal','meal','light','prompt','model','local','awaiting_review',0,0,0,?,'image/png',2,3,?)`, hash, content)
	require.NoError(t, err)
}

func hashArtwork(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func TestArtworkBlobRoundTripAndHashValidation(t *testing.T) {
	ctx := context.Background()
	db := artworkStorageDB(t)
	files := blobstore.NewFilesystemBlobStore(t.TempDir())
	repo := NewSQLite(db)
	content := []byte("generated image bytes")
	hash := hashArtwork(content)
	require.NoError(t, files.Put(ctx, artworkBlobPrefix+hash, bytes.NewReader(content), "image/png"))
	insertStoredArtwork(t, db, nil, hash)
	_, err := db.ExecContext(ctx, `UPDATE artwork_jobs SET content=NULL WHERE id='job'`)
	require.NoError(t, err)

	img, err := repo.Image(ctx, "home", "job", files)
	require.NoError(t, err)
	require.Equal(t, content, img.Bytes)
	_, err = repo.Image(ctx, "other", "job", files)
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, files.Put(ctx, artworkBlobPrefix+hash, bytes.NewReader([]byte("tampered")), "image/png"))
	_, err = repo.Image(ctx, "home", "job", files)
	require.Error(t, err)
}

func TestLegacyArtworkMigrationPersistsAndRetainsDataOnFailure(t *testing.T) {
	ctx := context.Background()
	db := artworkStorageDB(t)
	content := []byte("old sqlite artwork")
	insertStoredArtwork(t, db, content, "")
	root := t.TempDir()
	files := blobstore.NewFilesystemBlobStore(root)
	repo := NewSQLite(db)
	require.NoError(t, repo.MigrateLegacyImages(ctx, files))
	var stored []byte
	var hash string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT content,content_hash FROM artwork_jobs WHERE id='job'`).Scan(&stored, &hash))
	require.Empty(t, stored)
	require.Equal(t, hashArtwork(content), hash)
	img, err := repo.Image(ctx, "home", "job", files)
	require.NoError(t, err)
	require.Equal(t, content, img.Bytes)
	require.NoError(t, repo.MigrateLegacyImages(ctx, files))

	badDB := artworkStorageDB(t)
	insertStoredArtwork(t, badDB, content, "incorrect-hash")
	badRepo := NewSQLite(badDB)
	require.Error(t, badRepo.MigrateLegacyImages(ctx, files))
	require.NoError(t, badDB.QueryRowContext(ctx, `SELECT content FROM artwork_jobs WHERE id='job'`).Scan(&stored))
	require.Equal(t, content, stored)

	writeDB := artworkStorageDB(t)
	insertStoredArtwork(t, writeDB, content, hashArtwork(content))
	brokenRoot := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(brokenRoot, "sha256"), []byte("file blocks directory"), 0o600))
	writeRepo := NewSQLite(writeDB)
	require.Error(t, writeRepo.MigrateLegacyImages(ctx, blobstore.NewFilesystemBlobStore(brokenRoot)))
	require.NoError(t, writeDB.QueryRowContext(ctx, `SELECT content FROM artwork_jobs WHERE id='job'`).Scan(&stored))
	require.Equal(t, content, stored)
}

func TestLegacyRejectedArtworkMigrationPreservesPayloadWithoutBlockingRestart(t *testing.T) {
	ctx := context.Background()
	db := artworkStorageDB(t)
	content := []byte("rejected legacy artwork")
	insertStoredArtwork(t, db, content, "")
	_, err := db.ExecContext(ctx, `UPDATE artwork_jobs SET state='rejected' WHERE id='job'`)
	require.NoError(t, err)

	files := blobstore.NewFilesystemBlobStore(t.TempDir())
	repo := NewSQLite(db)
	require.NoError(t, repo.MigrateLegacyImages(ctx, files))
	require.NoError(t, repo.MigrateLegacyImages(ctx, files), "a subsequent API startup must remain idempotent")

	var stored []byte
	var hash string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT content,content_hash FROM artwork_jobs WHERE id='job'`).Scan(&stored, &hash))
	require.Empty(t, stored, "legacy SQLite payload should be migrated")
	require.Equal(t, hashArtwork(content), hash)
	rc, mime, err := files.Get(ctx, artworkBlobPrefix+hash)
	require.NoError(t, err, "rejected artwork bytes must remain preserved in the blob store")
	defer rc.Close()
	require.Equal(t, "image/png", mime)
	migrated, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.Equal(t, content, migrated)

	_, err = repo.Image(ctx, "home", "job", files)
	require.ErrorIs(t, err, ErrNotFound, "rejected artwork remains unavailable to normal image reads")
}
