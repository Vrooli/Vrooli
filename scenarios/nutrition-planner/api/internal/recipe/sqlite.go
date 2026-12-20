package recipe

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/api-core/database"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
)

type sqliteRepository struct {
	db    database.SQLExecutor
	clock schedule.Clock
}

func NewSQLiteRepository(db database.SQLExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db, clock}
}

const tf = time.RFC3339Nano

func (r *sqliteRepository) Create(ctx context.Context, w Recipe) (Recipe, error) {
	return r.write(ctx, func(repo *sqliteRepository) (Recipe, error) {
		return repo.create(ctx, w)
	})
}

func (r *sqliteRepository) write(ctx context.Context, operation func(*sqliteRepository) (Recipe, error)) (Recipe, error) {
	if _, ok := r.db.(*sql.Tx); ok {
		return operation(r)
	}
	db, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return Recipe{}, errors.New("recipe writes require a transaction")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Recipe{}, err
	}
	defer tx.Rollback()
	item, err := operation(&sqliteRepository{db: tx, clock: r.clock})
	if err != nil {
		return Recipe{}, err
	}
	if err := tx.Commit(); err != nil {
		return Recipe{}, err
	}
	return item, nil
}

func (r *sqliteRepository) create(ctx context.Context, w Recipe) (Recipe, error) {
	if item, found, err := r.replay(ctx, w.WorkspaceID, w.IdempotencyKey, w.RequestHash); found || err != nil {
		return item, err
	}
	if w.ID == "" {
		w.ID = uuid.NewString()
	}
	now := r.clock.Now().UTC()
	if w.CreatedAt.IsZero() {
		w.CreatedAt = now
	}
	if w.UpdatedAt.IsZero() {
		w.UpdatedAt = w.CreatedAt
	}
	if !w.saveDraft {
		w.Revision = 1
	}
	// A curated source or a non-draft create is a complete, canonical revision
	// and must be ready. Only an unpublished draft (revision zero) carries the
	// draft status; a revision-one recipe labeled draft could never be
	// published, because publishing is rejected for non-draft revisions.
	if w.CuratedSource != nil || !w.saveDraft {
		w.Status = "ready"
	} else if w.Status == "" {
		w.Status = pendingDraftStatus
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO recipes(id,workspace_id,current_revision,created_at,updated_at) VALUES(?,?,?,?,?)`, w.ID, w.WorkspaceID, w.Revision, w.CreatedAt.Format(tf), w.UpdatedAt.Format(tf)); err != nil {
		return Recipe{}, fmt.Errorf("insert recipe: %w", err)
	}
	if err := r.insertRevision(ctx, w); err != nil {
		return Recipe{}, fmt.Errorf("insert recipe revision: %w", err)
	}
	if w.CuratedSource != nil {
		raw, err := json.Marshal(w.CuratedSource)
		if err != nil {
			return Recipe{}, err
		}
		if _, err := r.db.ExecContext(ctx, `INSERT INTO recipe_collection_metadata(recipe_id,curated_source_json) VALUES(?,?)`, w.ID, string(raw)); err != nil {
			return Recipe{}, fmt.Errorf("insert curated recipe source: %w", err)
		}
	}
	if err := r.recordWrite(ctx, w, w.IdempotencyKey, w.RequestHash); err != nil {
		return Recipe{}, err
	}
	return w, nil
}

func (r *sqliteRepository) replay(ctx context.Context, workspaceID, key, fingerprint string) (Recipe, bool, error) {
	if key == "" {
		return Recipe{}, false, nil
	}
	var hash, existingID string
	err := r.db.QueryRowContext(ctx, `SELECT request_hash, recipe_id FROM recipe_idempotency WHERE workspace_id=? AND idempotency_key=?`, workspaceID, key).Scan(&hash, &existingID)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, false, nil
	}
	if err != nil {
		return Recipe{}, false, fmt.Errorf("check idempotency key: %w", err)
	}
	if hash != fingerprint {
		return Recipe{}, false, ErrIdempotencyConflict{key}
	}
	item, err := r.Get(ctx, existingID, workspaceID)
	return item, true, err
}

func (r *sqliteRepository) recordWrite(ctx context.Context, item Recipe, key, fingerprint string) error {
	if key == "" {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO recipe_idempotency(workspace_id,idempotency_key,request_hash,recipe_id,created_at) VALUES(?,?,?,?,?)`, item.WorkspaceID, key, fingerprint, item.ID, item.UpdatedAt.Format(tf))
	if err != nil {
		return fmt.Errorf("record idempotency key: %w", err)
	}
	return nil
}

const selectRecipe = `SELECT r.id,r.workspace_id,v.revision,v.name,v.notes,v.source_url,v.source_type,v.original_text,
	v.status,v.methods_json,v.groups_json,v.required_appliances_json,v.allergen_evidence_json,
	v.canonical_yield,v.serving_unit,v.ingredients_json,v.meal_slots_json,r.created_at,v.created_at,
	COALESCE(m.favorite,0),COALESCE(m.source_recipe_id,''),COALESCE(m.source_revision,0),COALESCE(m.curated_source_json,''),
	COALESCE(a.archived,(SELECT current.status='archived' FROM recipe_revisions current
		WHERE current.recipe_id=r.id AND current.revision=r.current_revision),0)
	FROM recipes r LEFT JOIN recipe_collection_metadata m ON m.recipe_id=r.id
	LEFT JOIN recipe_archives a ON a.recipe_id=r.id
	JOIN recipe_revisions v ON v.recipe_id=r.id AND v.workspace_id=r.workspace_id`

func (r *sqliteRepository) List(ctx context.Context, workspaceID string) ([]Recipe, error) {
	rows, err := r.db.QueryContext(ctx, selectRecipe+`
		WHERE r.workspace_id=? AND v.revision=r.current_revision ORDER BY r.updated_at DESC,r.id DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recipe
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	// Release the SQLite connection before reading adaptation provenance.
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for index := range out {
		if err := r.projectAdaptationEvidence(ctx, &out[index], false); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *sqliteRepository) Get(ctx context.Context, id, workspaceID string) (Recipe, error) {
	row := r.db.QueryRowContext(ctx, selectRecipe+` WHERE r.id=? AND v.revision=r.current_revision`, id)
	v, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, ErrNotFound{id}
	}
	if err != nil {
		return Recipe{}, err
	}
	if v.WorkspaceID != workspaceID {
		return Recipe{}, ErrForbidden{id}
	}
	err = r.projectAdaptationEvidence(ctx, &v, false)
	return v, err
}

func (r *sqliteRepository) GetRevision(ctx context.Context, id, workspaceID string, revision int64) (Recipe, error) {
	item, err := r.getRevision(ctx, id, workspaceID, revision)
	if err == nil {
		err = r.projectAdaptationEvidence(ctx, &item, false)
	}
	return item, err
}

func (r *sqliteRepository) getRevision(ctx context.Context, id, workspaceID string, revision int64) (Recipe, error) {
	if revision <= 0 {
		return Recipe{}, ErrNotFound{id}
	}
	row := r.db.QueryRowContext(ctx, selectRecipe+` WHERE r.id=? AND r.workspace_id=? AND v.revision=?`, id, workspaceID, revision)
	v, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, ErrNotFound{id}
	}
	return v, err
}

func (r *sqliteRepository) Update(ctx context.Context, in UpdateInput) (Recipe, error) {
	return r.write(ctx, func(repo *sqliteRepository) (Recipe, error) {
		return repo.update(ctx, in)
	})
}

func (r *sqliteRepository) update(ctx context.Context, in UpdateInput) (Recipe, error) {
	key, fingerprint := "", ""
	if in.ExpectedRevision == 0 && in.IdempotencyKey != "" {
		payload, _ := json.Marshal(in)
		key, fingerprint = in.IdempotencyKey, fmt.Sprintf("draft-update:%x", sha256.Sum256(payload))
		if item, found, err := r.replay(ctx, in.WorkspaceID, key, fingerprint); found || err != nil {
			return item, err
		}
	}
	cur, err := r.Get(ctx, in.ID, in.WorkspaceID)
	if err != nil {
		return Recipe{}, err
	}
	if in.ExpectedRevision != cur.Revision {
		return Recipe{}, ErrConflict{in.ID, in.ExpectedRevision, cur.Revision}
	}
	draft := cur.Revision == 0
	if draft && (in.DraftUpdatedAt == nil || !cur.UpdatedAt.Equal(*in.DraftUpdatedAt)) {
		return Recipe{}, ErrDraftConflict{}
	}
	if in.PublishDraft && !draft {
		return Recipe{}, ErrDraftConflict{}
	}
	next := cur
	if !draft || in.PublishDraft {
		next.Revision++
	}
	if in.PublishDraft {
		next.Status = "ready"
	}
	next.Name = in.Name
	next.Notes = in.Notes
	next.SourceURL = in.SourceURL
	next.SourceType = in.SourceType
	next.OriginalText = in.OriginalText
	if draft {
		next.OriginalText = cur.OriginalText
		next.SourceType = cur.SourceType
	}
	next.Methods = in.Methods
	next.Groups = in.Groups
	next.RequiredAppliances = in.RequiredAppliances
	next.AllergenEvidence = in.AllergenEvidence
	next.CanonicalYield = in.CanonicalYield
	next.ServingUnit = in.ServingUnit
	next.Ingredients = in.Ingredients
	inheritComposition(cur, &next)
	if err := r.reassessAdaptation(ctx, cur, &next, in.PublishDraft); err != nil {
		return Recipe{}, err
	}
	if in.MealSlots != nil {
		next.MealSlots = in.MealSlots
	}
	next.UpdatedAt = r.clock.Now().UTC()
	if !next.UpdatedAt.After(cur.UpdatedAt) {
		next.UpdatedAt = cur.UpdatedAt.Add(time.Nanosecond)
	}
	if draft {
		if _, err := r.db.ExecContext(ctx, `DELETE FROM recipe_revisions WHERE recipe_id=? AND workspace_id=? AND revision=0`, cur.ID, cur.WorkspaceID); err != nil {
			return Recipe{}, err
		}
	}
	if err := r.insertRevision(ctx, next); err != nil {
		return Recipe{}, err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE recipes SET current_revision=?,updated_at=? WHERE id=? AND workspace_id=? AND current_revision=?`, next.Revision, next.UpdatedAt.Format(tf), next.ID, next.WorkspaceID, cur.Revision)
	if err != nil {
		return Recipe{}, err
	}
	if count, err := result.RowsAffected(); err != nil {
		return Recipe{}, err
	} else if count != 1 {
		return Recipe{}, ErrDraftConflict{}
	}
	if err := r.recordWrite(ctx, next, key, fingerprint); err != nil {
		return Recipe{}, err
	}
	return next, nil
}

func (r *sqliteRepository) insertRevision(ctx context.Context, item Recipe) error {
	methods, _ := json.Marshal(item.Methods)
	groups, _ := json.Marshal(item.Groups)
	appliances, _ := json.Marshal(item.RequiredAppliances)
	evidence, _ := json.Marshal(item.AllergenEvidence)
	ingredients, _ := json.Marshal(item.Ingredients)
	mealSlots, _ := json.Marshal(item.MealSlots)
	_, err := r.db.ExecContext(ctx, `INSERT INTO recipe_revisions(recipe_id,revision,workspace_id,name,notes,source_url,source_type,original_text,status,methods_json,groups_json,required_appliances_json,allergen_evidence_json,canonical_yield,serving_unit,ingredients_json,meal_slots_json,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, item.ID, item.Revision, item.WorkspaceID, item.Name, item.Notes, item.SourceURL, item.SourceType, item.OriginalText, item.Status, string(methods), string(groups), string(appliances), string(evidence), item.CanonicalYield, item.ServingUnit, string(ingredients), string(mealSlots), item.UpdatedAt.Format(tf))
	return err
}

func scan(s interface{ Scan(...any) error }) (Recipe, error) {
	var v Recipe
	var c, u, methodsJSON, groupsJSON, appliancesJSON, evidenceJSON, ingredientsJSON, mealSlotsJSON, curatedSourceJSON string
	if err := s.Scan(&v.ID, &v.WorkspaceID, &v.Revision, &v.Name, &v.Notes, &v.SourceURL, &v.SourceType, &v.OriginalText, &v.Status, &methodsJSON, &groupsJSON, &appliancesJSON, &evidenceJSON, &v.CanonicalYield, &v.ServingUnit, &ingredientsJSON, &mealSlotsJSON, &c, &u, &v.Favorite, &v.AdaptedFrom.RecipeID, &v.AdaptedFrom.Revision, &curatedSourceJSON, &v.Archived); err != nil {
		return Recipe{}, err
	}
	var err error
	v.CreatedAt, err = time.Parse(tf, c)
	if err != nil {
		return Recipe{}, err
	}
	v.UpdatedAt, err = time.Parse(tf, u)
	if err != nil {
		return v, err
	}
	if methodsJSON != "" {
		if err := json.Unmarshal([]byte(methodsJSON), &v.Methods); err != nil {
			return Recipe{}, err
		}
	}
	if groupsJSON != "" {
		if err := json.Unmarshal([]byte(groupsJSON), &v.Groups); err != nil {
			return Recipe{}, err
		}
	}
	if appliancesJSON != "" {
		if err := json.Unmarshal([]byte(appliancesJSON), &v.RequiredAppliances); err != nil {
			return Recipe{}, err
		}
	}
	if evidenceJSON != "" {
		if err := json.Unmarshal([]byte(evidenceJSON), &v.AllergenEvidence); err != nil {
			return Recipe{}, err
		}
	}
	if ingredientsJSON != "" {
		if err := json.Unmarshal([]byte(ingredientsJSON), &v.Ingredients); err != nil {
			return Recipe{}, err
		}
	}
	if curatedSourceJSON != "" {
		if err := json.Unmarshal([]byte(curatedSourceJSON), &v.CuratedSource); err != nil {
			return Recipe{}, err
		}
	}
	if err := json.Unmarshal([]byte(mealSlotsJSON), &v.MealSlots); err != nil {
		return Recipe{}, err
	}
	return v, nil
}
