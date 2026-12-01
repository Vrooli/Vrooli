package recipe

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
)

func (r *sqliteRepository) SetFavorite(ctx context.Context, workspaceID, id string, favorite bool) error {
	result, err := r.db.ExecContext(ctx, `INSERT INTO recipe_collection_metadata(recipe_id, favorite)
		SELECT id, ? FROM recipes WHERE workspace_id=? AND id=? AND current_revision>0
		ON CONFLICT(recipe_id) DO UPDATE SET favorite=excluded.favorite`, favorite, workspaceID, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound{ID: id}
	}
	return nil
}

func (r *sqliteRepository) SetArchived(ctx context.Context, in ArchiveInput) (Recipe, error) {
	return r.write(ctx, func(repo *sqliteRepository) (Recipe, error) {
		current, err := repo.Get(ctx, in.ID, in.WorkspaceID)
		if err != nil {
			return Recipe{}, err
		}
		if current.Revision != in.ExpectedRevision {
			return Recipe{}, ErrConflict{in.ID, in.ExpectedRevision, current.Revision}
		}
		if current.Revision == 0 && (in.DraftUpdatedAt == nil || !current.UpdatedAt.Equal(*in.DraftUpdatedAt)) {
			return Recipe{}, ErrDraftConflict{}
		}
		if current.Archived == in.Archived {
			return current, nil
		}
		_, err = repo.db.ExecContext(ctx, `INSERT INTO recipe_archives(recipe_id,archived) VALUES(?,?)
			ON CONFLICT(recipe_id) DO UPDATE SET archived=excluded.archived`, current.ID, in.Archived)
		if err != nil {
			return Recipe{}, err
		}
		return repo.Get(ctx, in.ID, in.WorkspaceID)
	})
}

func (r *sqliteRepository) ForkDraft(ctx context.Context, workspaceID string, origin Origin, name, key string) (Recipe, error) {
	data, err := json.Marshal(struct {
		Origin Origin
		Name   string
	}{origin, name})
	if err != nil {
		return Recipe{}, err
	}
	fingerprint := fmt.Sprintf("recipe-fork:%x", sha256.Sum256(data))
	return r.write(ctx, func(repo *sqliteRepository) (Recipe, error) {
		if item, found, err := repo.replay(ctx, workspaceID, key, fingerprint); found || err != nil {
			return item, err
		}
		source, err := repo.GetRevision(ctx, origin.RecipeID, workspaceID, origin.Revision)
		if err != nil {
			return Recipe{}, err
		}
		source.ID, source.Revision, source.Name = "", 0, name
		source.CreatedAt, source.UpdatedAt = time.Time{}, time.Time{}
		source.Status, source.saveDraft = pendingDraftStatus, true
		source.Favorite, source.AdaptedFrom, source.CuratedSource = false, origin, nil
		source.Archived = false
		source.IdempotencyKey, source.RequestHash = key, fingerprint
		draft, err := repo.create(ctx, source)
		if err != nil {
			return Recipe{}, err
		}
		_, err = repo.db.ExecContext(ctx, `INSERT INTO recipe_collection_metadata(recipe_id,source_recipe_id,source_revision) VALUES(?,?,?)`, draft.ID, origin.RecipeID, origin.Revision)
		return draft, err
	})
}
