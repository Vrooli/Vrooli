package assistance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"

	"nutrition-planner/internal/jobs"
)

var ErrImportNotFound = errors.New("meal import not found")
var ErrImportAttemptsOutOfRange = errors.New("meal import attempts are outside the supported range")

func validateImportAttempts(attempts int) error {
	if attempts < 0 || attempts > math.MaxInt32 {
		return ErrImportAttemptsOutOfRange
	}
	return nil
}

type ImportSource struct {
	Kind  string
	Name  string
	Text  string
	Image []byte
}

type ImportedRecipe struct {
	OriginalText string
	FinalURL     string
	ObservedAt   string
	SourceDigest string
	Proposal     MealProposal
	Instructions []string
}

type ImportJob struct {
	ID          string
	WorkspaceID string
	Source      ImportSource
	State       jobs.State
	Attempts    int
	LeaseUntil  int64
	Result      ImportedRecipe
	ErrorCode   string
}

type ImportRepository interface {
	Stage(context.Context, ImportJob) (ImportJob, error)
	Get(context.Context, string, string) (ImportJob, error)
	Replace(context.Context, ImportJob, ImportJob) (bool, error)
}

type sqliteImportRepository struct {
	db    database.SQLExecutor
	blobs blobstore.BlobStore
}

const importImagePrefix = "sha256/"

func NewSQLiteImportRepository(db database.SQLExecutor, blobs ...blobstore.BlobStore) ImportRepository {
	r := &sqliteImportRepository{db: db}
	if len(blobs) > 0 {
		r.blobs = blobs[0]
	}
	return r
}

func (r *sqliteImportRepository) Stage(ctx context.Context, job ImportJob) (ImportJob, error) {
	key := ""
	if len(job.Source.Image) > 0 {
		if r.blobs == nil {
			return ImportJob{}, errors.New("recipe import image blob store is required")
		}
		sum := sha256.Sum256(job.Source.Image)
		key = importImagePrefix + hex.EncodeToString(sum[:])
		if err := r.blobs.Put(ctx, key, bytes.NewReader(job.Source.Image), "application/octet-stream"); err != nil {
			return ImportJob{}, err
		}
		stored, _, err := r.blobs.Get(ctx, key)
		if err != nil {
			return ImportJob{}, err
		}
		check, err := io.ReadAll(stored)
		_ = stored.Close()
		if err != nil || !bytes.Equal(check, job.Source.Image) {
			return ImportJob{}, errors.New("recipe import image blob verification failed")
		}
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO meal_capture_imports(id,workspace_id,source_kind,source_name,source_text,source_image,source_image_key,state)
		VALUES(?,?,?,?,?,X'',?,?) ON CONFLICT(id) DO NOTHING`, job.ID, job.WorkspaceID, job.Source.Kind, job.Source.Name, job.Source.Text, key, jobs.Queued)
	if err != nil {
		return ImportJob{}, err
	}
	return r.Get(ctx, job.WorkspaceID, job.ID)
}

func (r *sqliteImportRepository) Get(ctx context.Context, workspaceID, id string) (ImportJob, error) {
	job := ImportJob{ID: id, WorkspaceID: workspaceID}
	var raw string
	var legacy []byte
	var imageKey string
	err := r.db.QueryRowContext(ctx, `SELECT source_kind, source_name, source_text, source_image, COALESCE(source_image_key,''), state, attempts, lease_until_unix, result_json, error_code
		FROM meal_capture_imports WHERE workspace_id=? AND id=?`, workspaceID, id).Scan(
		&job.Source.Kind, &job.Source.Name, &job.Source.Text, &legacy, &imageKey, &job.State, &job.Attempts, &job.LeaseUntil, &raw, &job.ErrorCode)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportJob{}, ErrImportNotFound
	}
	if err != nil {
		return ImportJob{}, err
	}
	if err := validateImportAttempts(job.Attempts); err != nil {
		return ImportJob{}, err
	}
	job.Source.Image = legacy
	if imageKey != "" {
		if r.blobs == nil {
			return ImportJob{}, errors.New("recipe import image blob store is required")
		}
		reader, _, err := r.blobs.Get(ctx, imageKey)
		if err != nil {
			return ImportJob{}, err
		}
		job.Source.Image, err = io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			return ImportJob{}, err
		}
		sum := sha256.Sum256(job.Source.Image)
		if imageKey != importImagePrefix+hex.EncodeToString(sum[:]) {
			return ImportJob{}, errors.New("recipe import image hash does not match stored bytes")
		}
	}
	return job, json.Unmarshal([]byte(raw), &job.Result)
}

// MigrateLegacyImages moves retained recipe-import image BLOBs into the DataDir blob store.
// It writes and verifies each blob before clearing SQLite, so interrupted runs are safe to retry.
func (r *sqliteImportRepository) MigrateLegacyImages(ctx context.Context, blobs blobstore.BlobStore) error {
	if blobs == nil {
		return errors.New("recipe import image blob store is required")
	}
	if err := ensureImportImageKey(ctx, r.db); err != nil {
		return err
	}
	r.blobs = blobs
	rows, err := r.db.QueryContext(ctx, `SELECT workspace_id,id,source_image FROM meal_capture_imports WHERE length(source_image)>0`)
	if err != nil {
		return err
	}
	type item struct {
		ws, id string
		image  []byte
	}
	var pending []item
	for rows.Next() {
		var v item
		if err := rows.Scan(&v.ws, &v.id, &v.image); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, v := range pending {
		sum := sha256.Sum256(v.image)
		key := importImagePrefix + hex.EncodeToString(sum[:])
		if err := blobs.Put(ctx, key, bytes.NewReader(v.image), "application/octet-stream"); err != nil {
			return fmt.Errorf("migrate recipe import %s blob: %w", v.id, err)
		}
		reader, _, err := blobs.Get(ctx, key)
		if err != nil {
			return err
		}
		check, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			return err
		}
		if !bytes.Equal(check, v.image) {
			return fmt.Errorf("migrate recipe import %s: blob verification failed", v.id)
		}
		if _, err := r.db.ExecContext(ctx, `UPDATE meal_capture_imports SET source_image=X'',source_image_key=? WHERE workspace_id=? AND id=? AND length(source_image)>0`, key, v.ws, v.id); err != nil {
			return err
		}
	}
	return nil
}

func MigrateLegacyImportImages(ctx context.Context, db database.SQLExecutor, blobs blobstore.BlobStore) error {
	return (&sqliteImportRepository{db: db}).MigrateLegacyImages(ctx, blobs)
}

func ensureImportImageKey(ctx context.Context, db database.SQLExecutor) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(meal_capture_imports)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var def any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			return err
		}
		if name == "source_image_key" {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		_, err = db.ExecContext(ctx, `ALTER TABLE meal_capture_imports ADD COLUMN source_image_key TEXT NOT NULL DEFAULT ''`)
		return err
	}
	return nil
}

func (r *sqliteImportRepository) Replace(ctx context.Context, previous, next ImportJob) (bool, error) {
	if err := validateImportAttempts(next.Attempts); err != nil {
		return false, err
	}
	resultJSON, err := json.Marshal(next.Result)
	if err != nil {
		return false, err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE meal_capture_imports SET state=?, attempts=?, lease_until_unix=?, result_json=?, error_code=?
		WHERE workspace_id=? AND id=? AND state=? AND attempts=?`,
		next.State, next.Attempts, next.LeaseUntil, string(resultJSON), next.ErrorCode,
		previous.WorkspaceID, previous.ID, previous.State, previous.Attempts)
	if err != nil {
		return false, err
	}
	updated, err := result.RowsAffected()
	return updated > 0, err
}

func (j ImportJob) interrupted(now time.Time) bool {
	return j.State == jobs.Running && j.LeaseUntil <= now.Unix()
}
