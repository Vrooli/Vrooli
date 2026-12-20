package planning

import (
	"context"

	"nutrition-planner/internal/recipe"
)

// recipeReads shares pinned revisions across the projections of one read
// request. Never attach it to a long-lived handler: even pinned recipes
// include current workspace evidence such as archive state.
type recipeReads struct {
	recipe.Service
	revisions map[recipeReadKey]recipe.Recipe
}

type recipeReadKey struct {
	workspace, id string
	revision      int64
}

func newRecipeReads(service recipe.Service) *recipeReads {
	return &recipeReads{Service: service, revisions: make(map[recipeReadKey]recipe.Recipe)}
}

func (r *recipeReads) GetRevision(ctx context.Context, id, workspace string, revision int64) (recipe.Recipe, error) {
	key := recipeReadKey{workspace, id, revision}
	if item, ok := r.revisions[key]; ok {
		return item, nil
	}
	item, err := r.Service.GetRevision(ctx, id, workspace, revision)
	if err == nil {
		r.revisions[key] = item
	}
	return item, err
}
