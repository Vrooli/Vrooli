package artwork

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
)

type SQLite struct {
	db database.SQLTxExecutor
}

const artworkBlobPrefix = "sha256/"

func NewSQLite(db database.SQLTxExecutor) *SQLite { return &SQLite{db: db} }

const jobFields = `id,workspace_id,recipe_id,recipe_revision,recipe_revision_created_at,recipe_name,kind,appearance,prompt,
	model_id,provider_url,state,expires_at,maximum_provider_charge_cents,detail,provider_job_id,tier,content_hash,content_type,width,height,
	COALESCE((SELECT version FROM artwork_job_prompt_configs c WHERE c.job_id=artwork_jobs.id),''),
	COALESCE((SELECT snapshot FROM artwork_job_prompt_configs c WHERE c.job_id=artwork_jobs.id),'')`

const matchesRecipeRevision = `EXISTS (
	SELECT 1 FROM recipe_revisions v WHERE v.workspace_id=artwork_jobs.workspace_id
	AND v.recipe_id=artwork_jobs.recipe_id AND v.revision=artwork_jobs.recipe_revision
	AND v.created_at=artwork_jobs.recipe_revision_created_at)`

func scanJob(row interface{ Scan(...any) error }) (Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.WorkspaceID, &j.Target.RecipeID, &j.Target.Revision, &j.revisionCreatedAt, &j.RecipeName, &j.Target.Kind, &j.Target.Appearance,
		&j.Prompt, &j.ModelID, &j.providerURL, &j.State, &j.Expires, &j.MaximumProviderChargeCents, &j.Detail, &j.ProviderJobID, &j.Tier,
		&j.ContentHash, &j.ContentType, &j.Width, &j.Height, &j.PromptConfigVersion, &j.PromptConfigSnapshot)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	if err := validateImageDimensions(j.Width, j.Height); err != nil {
		return Job{}, fmt.Errorf("invalid persisted artwork dimensions: %w", err)
	}
	return j, nil
}

func (s *SQLite) permission(ctx context.Context, ws string) (bool, error) {
	var enabled bool
	err := s.db.QueryRowContext(ctx, `SELECT local_enabled FROM artwork_permission WHERE workspace_id = ?`, ws).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return enabled, err
}

func (s *SQLite) setPermission(ctx context.Context, ws string, enable bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO artwork_permission (workspace_id,local_enabled) VALUES (?,?) 
		ON CONFLICT(workspace_id) DO UPDATE SET local_enabled=excluded.local_enabled`, ws, enable)
	return err
}

func (s *SQLite) recipeRevision(ctx context.Context, ws string, target Target) (name, createdAt string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT name,created_at FROM recipe_revisions WHERE workspace_id=? AND recipe_id=? AND revision=?`,
		ws, target.RecipeID, target.Revision).Scan(&name, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func (s *SQLite) quote(ctx context.Context, j Job, fingerprint string, now int64) (Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `INSERT INTO artwork_jobs (id,workspace_id,fingerprint,recipe_id,recipe_revision,recipe_revision_created_at,recipe_name,kind,appearance,prompt,model_id,provider_url,state,expires_at,created_at,maximum_provider_charge_cents)
		SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS (SELECT 1 FROM artwork_permission WHERE workspace_id=? AND local_enabled=1)
		ON CONFLICT(workspace_id,fingerprint) DO UPDATE SET expires_at=
			CASE WHEN artwork_jobs.state='quoted' AND artwork_jobs.expires_at <= excluded.created_at THEN excluded.expires_at ELSE artwork_jobs.expires_at END
		RETURNING id`, j.ID, j.WorkspaceID, fingerprint, j.Target.RecipeID, j.Target.Revision, j.revisionCreatedAt, j.RecipeName, j.Target.Kind,
		j.Target.Appearance, j.Prompt, j.ModelID, j.providerURL, j.State, j.Expires, now, j.MaximumProviderChargeCents, j.WorkspaceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrOff
	}
	if err != nil {
		return Job{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO artwork_job_prompt_configs(job_id,version,snapshot) VALUES (?,?,?) ON CONFLICT(job_id) DO NOTHING`, id, j.PromptConfigVersion, j.PromptConfigSnapshot); err != nil {
		return Job{}, err
	}
	job, err := scanJob(tx.QueryRowContext(ctx, `SELECT `+jobFields+` FROM artwork_jobs WHERE workspace_id=? AND id=?`, j.WorkspaceID, id))
	if errors.Is(err, ErrNotFound) {
		return Job{}, ErrOff
	}
	if err == nil {
		err = tx.Commit()
	}
	return job, err
}

func (s *SQLite) get(ctx context.Context, ws, id string) (Job, error) {
	return scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobFields+` FROM artwork_jobs WHERE workspace_id=? AND id=?`, ws, id))
}

func (s *SQLite) list(ctx context.Context, ws string, active bool) ([]Job, error) {
	filter := " ORDER BY created_at DESC,id DESC LIMIT 100"
	if active {
		filter = ` AND state='available' AND ` + matchesRecipeRevision + ` ORDER BY recipe_id,recipe_revision,kind,appearance`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+jobFields+` FROM artwork_jobs WHERE workspace_id=?`+filter, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *SQLite) accept(ctx context.Context, j Job, now int64) error {
	// The workspace permission, unexpired quote, and enforceable budget bound
	// are checked in the same write that reserves this attempt.
	res, err := s.db.ExecContext(ctx, `UPDATE artwork_jobs SET state='queued',reservation='held'
		WHERE id=? AND workspace_id=? AND state='quoted' AND expires_at>? AND maximum_provider_charge_cents=0
		AND EXISTS (SELECT 1 FROM artwork_permission WHERE workspace_id=? AND local_enabled=1)
		AND `+matchesRecipeRevision, j.ID, j.WorkspaceID, now, j.WorkspaceID)
	return oneRow(res, err)
}

func (s *SQLite) start(ctx context.Context, j Job) error {
	res, err := s.db.ExecContext(ctx, `UPDATE artwork_jobs SET state='submitting',detail=''
		WHERE id=? AND workspace_id=? AND state=? AND reservation='held'
		AND EXISTS (SELECT 1 FROM artwork_permission WHERE workspace_id=? AND local_enabled=1)
		AND `+matchesRecipeRevision,
		j.ID, j.WorkspaceID, j.State, j.WorkspaceID)
	return oneRow(res, err)
}

func (s *SQLite) change(ctx context.Context, j Job, state State, detail string, remote RemoteJob, art Image) error {
	// A CAS keeps repeat actions and overlapping reads from settling or importing
	// an attempt twice. Nothing can release a held reservation on a failed read.
	res, err := s.db.ExecContext(ctx, `UPDATE artwork_jobs SET state=?,detail=?,
		provider_job_id=COALESCE(NULLIF(?,''),provider_job_id), tier=COALESCE(NULLIF(?,''),tier),
		content_hash=COALESCE(NULLIF(?,''),content_hash), content_type=COALESCE(NULLIF(?,''),content_type),
		width=COALESCE(NULLIF(?,0),width),height=COALESCE(NULLIF(?,0),height),
		reservation=CASE WHEN reservation='held' AND ?='canceled' THEN 'released'
			WHEN reservation='held' AND ? IN ('failed','awaiting_review') THEN 'settled' ELSE reservation END
		WHERE id=? AND workspace_id=? AND state=?`,
		state, detail, remote.ID, remote.Tier, art.Hash, art.ContentType, art.Width, art.Height, state, state, j.ID, j.WorkspaceID, j.State)
	return oneRow(res, err)
}

func (s *SQLite) activate(ctx context.Context, j Job) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE artwork_jobs SET state='approved' WHERE workspace_id=? AND recipe_id=?
		AND recipe_revision=? AND kind=? AND appearance=? AND state='available' AND id<>?`,
		j.WorkspaceID, j.Target.RecipeID, j.Target.Revision, j.Target.Kind, j.Target.Appearance, j.ID)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE artwork_jobs SET state='available' WHERE workspace_id=? AND id=?
		AND state IN ('approved','available') AND content_hash<>'' AND EXISTS (
		SELECT 1 FROM recipes r JOIN recipe_revisions v ON r.id=v.recipe_id AND r.workspace_id=v.workspace_id
		AND v.revision=r.current_revision WHERE r.workspace_id=? AND r.id=? AND r.current_revision=? AND v.created_at=?)`,
		j.WorkspaceID, j.ID, j.WorkspaceID, j.Target.RecipeID, j.Target.Revision, j.revisionCreatedAt)
	if err := oneRow(res, err); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) Image(ctx context.Context, ws, id string, blobs blobstore.BlobStore) (Image, error) {
	var art Image
	err := s.db.QueryRowContext(ctx, `SELECT content,content_type,content_hash,width,height FROM artwork_jobs
		WHERE workspace_id=? AND id=? AND state IN ('awaiting_review','approved','available') AND content IS NOT NULL`, ws, id).
		Scan(&art.Bytes, &art.ContentType, &art.Hash, &art.Width, &art.Height)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Image{}, err
	}
	if blobs == nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s.imageReference(ctx, ws, id)
		}
		if !validArtworkHash(art.Bytes, art.Hash) {
			return Image{}, errors.New("legacy artwork hash does not match stored bytes")
		}
		return art, nil
	}
	if err == nil {
		art, err = s.migrateLegacyImage(ctx, ws, id, art, blobs)
		if err != nil {
			return Image{}, err
		}
		return art, nil
	}
	return s.imageReference(ctx, ws, id, blobs)
}

func (s *SQLite) imageReference(ctx context.Context, ws, id string, stores ...blobstore.BlobStore) (Image, error) {
	var art Image
	err := s.db.QueryRowContext(ctx, `SELECT content_type,content_hash,width,height FROM artwork_jobs
		WHERE workspace_id=? AND id=? AND state IN ('awaiting_review','approved','available') AND content_hash<>''`, ws, id).
		Scan(&art.ContentType, &art.Hash, &art.Width, &art.Height)
	if errors.Is(err, sql.ErrNoRows) {
		return Image{}, ErrNotFound
	}
	if err != nil {
		return Image{}, err
	}
	if err := validateImageDimensions(art.Width, art.Height); err != nil {
		return Image{}, fmt.Errorf("invalid persisted artwork dimensions: %w", err)
	}
	if len(stores) == 0 || stores[0] == nil {
		return Image{}, ErrNotFound
	}
	rc, mime, err := stores[0].Get(ctx, artworkBlobPrefix+art.Hash)
	if err != nil {
		return Image{}, fmt.Errorf("load artwork blob: %w", err)
	}
	defer rc.Close()
	art.Bytes, err = io.ReadAll(rc)
	if err != nil {
		return Image{}, fmt.Errorf("read artwork blob: %w", err)
	}
	if mime != "" && mime != art.ContentType {
		return Image{}, errors.New("artwork blob content type does not match database metadata")
	}
	if !validArtworkHash(art.Bytes, art.Hash) {
		return Image{}, errors.New("artwork blob hash does not match database metadata")
	}
	return art, nil
}

func (s *SQLite) migrateLegacyImage(ctx context.Context, ws, id string, art Image, blobs blobstore.BlobStore) (Image, error) {
	sum := sha256.Sum256(art.Bytes)
	actualHash := hex.EncodeToString(sum[:])
	if art.Hash != "" && art.Hash != actualHash {
		return Image{}, errors.New("legacy artwork hash does not match stored bytes")
	}
	art.Hash = actualHash
	if err := blobs.Put(ctx, artworkBlobPrefix+art.Hash, bytes.NewReader(art.Bytes), art.ContentType); err != nil {
		return Image{}, fmt.Errorf("migrate legacy artwork blob: %w", err)
	}
	// Move retained payloads for every state, including rejected and other
	// terminal jobs. Those images are not served by Image, but keeping their
	// bytes in the blob store preserves the historical job data while allowing
	// startup migration to clear the legacy SQLite BLOB column.
	res, err := s.db.ExecContext(ctx, `UPDATE artwork_jobs SET content=NULL,content_hash=?,content_type=? WHERE workspace_id=? AND id=? AND content IS NOT NULL`, art.Hash, art.ContentType, ws, id)
	if err != nil {
		return Image{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return Image{}, err
		}
		// Another reader may have completed migration (or the row may have been
		// deleted). The content-addressed blob was successfully written above.
		return art, nil
	}
	return art, nil
}

// MigrateLegacyImages moves existing database BLOBs into the content-addressed
// data directory. It is safe to run at startup and is idempotent.
func (s *SQLite) MigrateLegacyImages(ctx context.Context, blobs blobstore.BlobStore) error {
	if blobs == nil {
		return errors.New("artwork blob store is required")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT workspace_id,id FROM artwork_jobs WHERE content IS NOT NULL`)
	if err != nil {
		return err
	}
	type legacy struct {
		ws, id string
	}
	var pending []legacy
	for rows.Next() {
		var item legacy
		if err := rows.Scan(&item.ws, &item.id); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range pending {
		var art Image
		err := s.db.QueryRowContext(ctx, `SELECT content,content_type,content_hash,width,height FROM artwork_jobs WHERE workspace_id=? AND id=? AND content IS NOT NULL`, item.ws, item.id).
			Scan(&art.Bytes, &art.ContentType, &art.Hash, &art.Width, &art.Height)
		if errors.Is(err, sql.ErrNoRows) {
			continue // Another startup reader completed this row's migration.
		}
		if err != nil {
			return err
		}
		if _, err := s.migrateLegacyImage(ctx, item.ws, item.id, art, blobs); err != nil {
			return fmt.Errorf("migrate artwork %s: %w", item.id, err)
		}
	}
	return nil
}

func validArtworkHash(data []byte, expected string) bool {
	sum := sha256.Sum256(data)
	return expected != "" && hex.EncodeToString(sum[:]) == expected
}

func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}
