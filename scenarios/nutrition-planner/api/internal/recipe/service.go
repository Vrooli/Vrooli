package recipe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"nutrition-planner/internal/decimalx"
)

type Service interface {
	Create(context.Context, CreateInput) (Recipe, error)
	List(context.Context, string) ([]Recipe, error)
	Get(context.Context, string, string) (Recipe, error)
	GetRevision(context.Context, string, string, int64) (Recipe, error)
	Update(context.Context, UpdateInput) (Recipe, error)
}

// CollectionService adds private collection actions to the recipe service.
type CollectionService interface {
	Service
	SetFavorite(context.Context, string, string, bool) error
	SetArchived(context.Context, ArchiveInput) (Recipe, error)
	ForkDraft(context.Context, string, Origin, string, string) (Recipe, error)
}
type service struct{ repo Repository }

const pendingDraftStatus = "draft"

func NewService(r Repository) CollectionService { return &service{r} }
func (s *service) Create(ctx context.Context, in CreateInput) (Recipe, error) {
	in.Name = strings.TrimSpace(in.Name)
	if err := validateName(in.Name); err != nil {
		return Recipe{}, err
	}
	if in.WorkspaceID == "" {
		return Recipe{}, fmt.Errorf("workspace_id: must not be empty")
	}
	if in.ServingUnit == "" {
		in.ServingUnit = "serving"
	}
	var err error
	in.MealSlots, err = NormalizeMealSlots(in.MealSlots)
	if err != nil {
		return Recipe{}, err
	}
	if in.Composition != nil {
		return s.createComposition(ctx, in)
	}
	if err := validateRecipeMethods(in.Methods, in.Ingredients); err != nil {
		return Recipe{}, err
	}
	item := Recipe{ID: in.ID, WorkspaceID: in.WorkspaceID, Name: in.Name, Notes: in.Notes, SourceURL: in.SourceURL, SourceType: in.SourceType, OriginalText: in.OriginalText, CanonicalYield: in.CanonicalYield, ServingUnit: in.ServingUnit, Ingredients: in.Ingredients, IdempotencyKey: strings.TrimSpace(in.IdempotencyKey), RequestHash: RequestHash(in), Methods: in.Methods, Groups: in.Groups, RequiredAppliances: in.RequiredAppliances, AllergenEvidence: in.AllergenEvidence, MealSlots: in.MealSlots, saveDraft: in.SaveDraft, CuratedSource: in.CuratedSource}
	return s.repo.Create(ctx, item)
}
func (s *service) List(ctx context.Context, w string) ([]Recipe, error) { return s.repo.List(ctx, w) }
func (s *service) Get(ctx context.Context, id, w string) (Recipe, error) {
	return s.repo.Get(ctx, id, w)
}
func (s *service) GetRevision(ctx context.Context, id, w string, revision int64) (Recipe, error) {
	return s.repo.GetRevision(ctx, id, w, revision)
}

func (s *service) SetFavorite(ctx context.Context, workspaceID, id string, favorite bool) error {
	return s.repo.SetFavorite(ctx, workspaceID, id, favorite)
}

func (s *service) SetArchived(ctx context.Context, in ArchiveInput) (Recipe, error) {
	if in.ID == "" || in.ExpectedRevision < 0 {
		return Recipe{}, ErrInvalid{"recipe", "choose a saved recipe and its current revision"}
	}
	return s.repo.SetArchived(ctx, in)
}

func (s *service) ForkDraft(ctx context.Context, workspaceID string, origin Origin, name, key string) (Recipe, error) {
	name, key = strings.TrimSpace(name), strings.TrimSpace(key)
	if err := validateName(name); err != nil {
		return Recipe{}, err
	}
	if origin.RecipeID == "" || origin.Revision < 1 {
		return Recipe{}, ErrInvalid{"source", "choose an immutable recipe revision"}
	}
	if key == "" {
		return Recipe{}, ErrInvalid{"idempotency_key", "is required"}
	}
	return s.repo.ForkDraft(ctx, workspaceID, origin, name, key)
}

func RequestHash(in CreateInput) string {
	methods, _ := json.Marshal(in.Methods)
	groups, _ := json.Marshal(in.Groups)
	appliances, _ := json.Marshal(in.RequiredAppliances)
	evidence, _ := json.Marshal(in.AllergenEvidence)
	ingredients, _ := json.Marshal(in.Ingredients)
	fields := []string{strings.TrimSpace(in.WorkspaceID), strings.TrimSpace(in.Name), in.Notes, in.SourceURL, in.SourceType, in.OriginalText, in.CanonicalYield, in.ServingUnit, string(ingredients), string(methods), string(groups), string(appliances), string(evidence)}
	// Omit the new field for unclassified recipes to retain existing idempotency keys.
	if len(in.MealSlots) > 0 {
		slots, _ := json.Marshal(in.MealSlots)
		fields = append(fields, string(slots))
	}
	if in.SaveDraft {
		fields = append(fields, "pending-draft")
	}
	h := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(h[:])
}

func (s *service) Update(ctx context.Context, in UpdateInput) (Recipe, error) {
	in.Name = strings.TrimSpace(in.Name)
	if err := validateName(in.Name); err != nil {
		return Recipe{}, err
	}
	if in.ServingUnit == "" {
		in.ServingUnit = "serving"
	}
	var err error
	in.MealSlots, err = NormalizeMealSlots(in.MealSlots)
	if err != nil {
		return Recipe{}, err
	}
	if err := validateRecipeMethods(in.Methods, in.Ingredients); err != nil {
		return Recipe{}, err
	}
	if in.PublishDraft {
		if err := validateReviewedRecipe(in); err != nil {
			return Recipe{}, err
		}
	}
	return s.repo.Update(ctx, in)
}

func validateReviewedRecipe(in UpdateInput) error {
	yield, err := decimalx.Parse(in.CanonicalYield)
	sign, compareErr := decimalx.Compare(yield, decimalx.KnownInt(0))
	if err != nil || compareErr != nil || sign <= 0 {
		return ErrInvalid{Field: "canonical_yield", Reason: "enter a positive recipe yield"}
	}
	for _, ingredient := range in.Ingredients {
		if strings.TrimSpace(ingredient.Name) == "" {
			return ErrInvalid{Field: "ingredients", Reason: "name each ingredient"}
		}
		if strings.TrimSpace(ingredient.Amount) == "" {
			continue
		}
		amount, err := decimalx.Parse(ingredient.Amount)
		sign, _ := decimalx.Compare(amount, decimalx.KnownInt(0))
		if err != nil || sign < 0 {
			return ErrInvalid{Field: "ingredients", Reason: "enter non-negative amounts or leave them unknown"}
		}
	}
	if len(in.Methods) == 0 {
		return ErrInvalid{Field: "methods", Reason: "add a method for this recipe"}
	}
	for _, method := range in.Methods {
		if len(method.Steps) == 0 && method.PreparationMode != "ready_to_eat" {
			return ErrInvalid{Field: "methods", Reason: "add instructions for each method"}
		}
		for _, step := range method.Steps {
			if strings.TrimSpace(step.Instruction) == "" {
				return ErrInvalid{Field: "methods", Reason: "write instructions for each step"}
			}
		}
	}
	return nil
}

func ingredientIDs(items []Ingredient) map[string]bool {
	available := make(map[string]bool, len(items))
	for _, item := range items {
		if item.ID != "" {
			available[item.ID] = true
		}
	}
	return available
}
