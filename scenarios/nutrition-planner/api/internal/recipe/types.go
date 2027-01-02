package recipe

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type Recipe struct {
	ID, WorkspaceID                                          string
	Revision                                                 int64
	Name, Notes, SourceURL, SourceType, OriginalText, Status string
	CanonicalYield, ServingUnit                              string
	Ingredients                                              []Ingredient
	CreatedAt, UpdatedAt                                     time.Time
	IdempotencyKey, RequestHash                              string
	saveDraft                                                bool
	Methods                                                  []Method
	Groups, RequiredAppliances                               []string
	MealSlots                                                []string
	AllergenEvidence                                         map[string]string
	Favorite                                                 bool
	Archived                                                 bool
	AdaptedFrom                                              Origin
	CuratedSource                                            *CuratedSource
}

type Origin struct {
	RecipeID string
	Revision int64
}

type CuratedSource struct {
	Key         string `json:"key"`
	Revision    int64  `json:"revision"`
	Attribution string `json:"attribution"`
	Rights      string `json:"rights"`
}
type (
	Ingredient struct {
		ID, Name, Amount, Unit, Preparation string
		Discrete                            bool
		CatalogRevisionID                   string `json:",omitempty"`
		CatalogRevision                     int64  `json:",omitempty"`
	}
	CreateInput struct {
		ID                                                                                                         string
		WorkspaceID, Name, Notes, SourceURL, SourceType, OriginalText, IdempotencyKey, CanonicalYield, ServingUnit string
		Methods                                                                                                    []Method
		Groups, RequiredAppliances                                                                                 []string
		MealSlots                                                                                                  []string
		AllergenEvidence                                                                                           map[string]string
		Ingredients                                                                                                []Ingredient
		SaveDraft                                                                                                  bool
		CuratedSource                                                                                              *CuratedSource
		Composition                                                                                                *MealComposition
	}
	UpdateInput struct {
		WorkspaceID, ID                                                                               string
		ExpectedRevision                                                                              int64
		Name, Notes, SourceURL, SourceType, OriginalText, IdempotencyKey, CanonicalYield, ServingUnit string
		Methods                                                                                       []Method
		Groups, RequiredAppliances                                                                    []string
		MealSlots                                                                                     []string
		AllergenEvidence                                                                              map[string]string
		Ingredients                                                                                   []Ingredient
		DraftUpdatedAt                                                                                *time.Time
		PublishDraft                                                                                  bool
	}
	ArchiveInput struct {
		WorkspaceID, ID  string
		ExpectedRevision int64
		Archived         bool
		DraftUpdatedAt   *time.Time
	}
)

type Repository interface {
	Create(context.Context, Recipe) (Recipe, error)
	List(context.Context, string) ([]Recipe, error)
	Get(context.Context, string, string) (Recipe, error)
	GetRevision(context.Context, string, string, int64) (Recipe, error)
	Update(context.Context, UpdateInput) (Recipe, error)
	SetFavorite(context.Context, string, string, bool) error
	SetArchived(context.Context, ArchiveInput) (Recipe, error)
	ForkDraft(context.Context, string, Origin, string, string) (Recipe, error)
}
type ErrNotFound struct{ ID string }

func (e ErrNotFound) Error() string { return fmt.Sprintf("recipe %q not found", e.ID) }

type ErrForbidden struct{ ID string }

func (e ErrForbidden) Error() string { return fmt.Sprintf("recipe %q is outside the workspace", e.ID) }

type ErrConflict struct {
	ID               string
	Expected, Actual int64
}

func (e ErrConflict) Error() string {
	return fmt.Sprintf("recipe %q revision conflict: expected %d, actual %d", e.ID, e.Expected, e.Actual)
}

type ErrDraftConflict struct{}

func (ErrDraftConflict) Error() string {
	return "This draft has changed. Reopen it before saving again."
}

type ErrInvalid struct{ Field, Reason string }

func (e ErrInvalid) Error() string { return e.Field + ": " + e.Reason }

type ErrIdempotencyConflict struct{ Key string }

func (e ErrIdempotencyConflict) Error() string {
	return fmt.Sprintf("idempotency key %q was used with a different payload", e.Key)
}

func validateName(n string) error {
	if strings.TrimSpace(n) == "" {
		return ErrInvalid{"name", "must not be empty"}
	}
	return nil
}
