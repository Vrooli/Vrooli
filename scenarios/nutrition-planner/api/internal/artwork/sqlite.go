package artwork

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
)

type SQLite struct {
	db database.SQLTxExecutor
}

func NewSQLite(db database.SQLTxExecutor) *SQLite { return &SQLite{db: db} }

const jobFields = `id,workspace_id,recipe_id,recipe_revision,recipe_revision_created_at,recipe_name,kind,appearance,prompt,
	model_id,provider_url,state,expires_at,maximum_provider_charge_cents,detail,provider_job_id,tier,content_hash,content_type,width,height`

const matchesRecipeRevision = `EXISTS (
	SELECT 1 FROM recipe_revisions v WHERE v.workspace_id=artwork_jobs.workspace_id
	AND v.recipe_id=artwork_jobs.recipe_id AND v.revision=artwork_jobs.recipe_revision
	AND v.created_at=artwork_jobs.recipe_revision_created_at)`

func scanJob(row interface{ Scan(...any) error }) (Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.WorkspaceID, &j.Target.RecipeID, &j.Target.Revision, &j.revisionCreatedAt, &j.RecipeName, &j.Target.Kind, &j.Target.Appearance,
		&j.Prompt, &j.ModelID, &j.providerURL, &j.State, &j.Expires, &j.MaximumProviderChargeCents, &j.Detail, &j.ProviderJobID, &j.Tier,
		&j.ContentHash, &j.ContentType, &j.Width, &j.Height)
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
	row := s.db.QueryRowContext(ctx, `INSERT INTO artwork_jobs (id,workspace_id,fingerprint,recipe_id,recipe_revision,recipe_revision_created_at,recipe_name,kind,appearance,prompt,model_id,provider_url,state,expires_at,created_at,maximum_provider_charge_cents)
		SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS (SELECT 1 FROM artwork_permission WHERE workspace_id=? AND local_enabled=1)
		ON CONFLICT(workspace_id,fingerprint) DO UPDATE SET expires_at=
			CASE WHEN artwork_jobs.state='quoted' AND artwork_jobs.expires_at <= excluded.created_at THEN excluded.expires_at ELSE artwork_jobs.expires_at END
		RETURNING `+jobFields, j.ID, j.WorkspaceID, fingerprint, j.Target.RecipeID, j.Target.Revision, j.revisionCreatedAt, j.RecipeName, j.Target.Kind,
		j.Target.Appearance, j.Prompt, j.ModelID, j.providerURL, j.State, j.Expires, now, j.MaximumProviderChargeCents, j.WorkspaceID)
	job, err := scanJob(row)
	if errors.Is(err, ErrNotFound) {
		return Job{}, ErrOff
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
		content=COALESCE(?,content),content_hash=COALESCE(NULLIF(?,''),content_hash), content_type=COALESCE(NULLIF(?,''),content_type),
		width=COALESCE(NULLIF(?,0),width),height=COALESCE(NULLIF(?,0),height),
		reservation=CASE WHEN reservation='held' AND ?='canceled' THEN 'released'
			WHEN reservation='held' AND ? IN ('failed','awaiting_review') THEN 'settled' ELSE reservation END
		WHERE id=? AND workspace_id=? AND state=?`,
		state, detail, remote.ID, remote.Tier, art.Bytes, art.Hash, art.ContentType, art.Width, art.Height, state, state, j.ID, j.WorkspaceID, j.State)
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
		AND state IN ('approved','available') AND content IS NOT NULL AND EXISTS (
		SELECT 1 FROM recipes r JOIN recipe_revisions v ON r.id=v.recipe_id AND r.workspace_id=v.workspace_id
		AND v.revision=r.current_revision WHERE r.workspace_id=? AND r.id=? AND r.current_revision=? AND v.created_at=?)`,
		j.WorkspaceID, j.ID, j.WorkspaceID, j.Target.RecipeID, j.Target.Revision, j.revisionCreatedAt)
	if err := oneRow(res, err); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) Image(ctx context.Context, ws, id string) (Image, error) {
	var art Image
	err := s.db.QueryRowContext(ctx, `SELECT content,content_type,content_hash,width,height FROM artwork_jobs
		WHERE workspace_id=? AND id=? AND state IN ('awaiting_review','approved','available') AND content IS NOT NULL`, ws, id).
		Scan(&art.Bytes, &art.ContentType, &art.Hash, &art.Width, &art.Height)
	if errors.Is(err, sql.ErrNoRows) {
		return Image{}, ErrNotFound
	}
	return art, err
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
