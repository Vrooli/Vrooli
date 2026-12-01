package recipe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

type Service interface {
	Create(context.Context, CreateInput) (Recipe, error)
	List(context.Context, string) ([]Recipe, error)
	Get(context.Context, string, string) (Recipe, error)
	GetRevision(context.Context, string, string, int64) (Recipe, error)
	Update(context.Context, UpdateInput) (Recipe, error)
}
type service struct{ repo Repository }

func NewService(r Repository) Service { return &service{r} }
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
	if err := validateRecipeMethods(in.Methods, in.Ingredients); err != nil {
		return Recipe{}, err
	}
	return s.repo.Create(ctx, Recipe{ID: in.ID, WorkspaceID: in.WorkspaceID, Name: in.Name, Notes: in.Notes, SourceURL: in.SourceURL, SourceType: in.SourceType, OriginalText: in.OriginalText, CanonicalYield: in.CanonicalYield, ServingUnit: in.ServingUnit, Ingredients: in.Ingredients, IdempotencyKey: strings.TrimSpace(in.IdempotencyKey), RequestHash: RequestHash(in), Methods: in.Methods, Groups: in.Groups, RequiredAppliances: in.RequiredAppliances, AllergenEvidence: in.AllergenEvidence, MealSlots: in.MealSlots})
}
func (s *service) List(ctx context.Context, w string) ([]Recipe, error) { return s.repo.List(ctx, w) }
func (s *service) Get(ctx context.Context, id, w string) (Recipe, error) {
	return s.repo.Get(ctx, id, w)
}
func (s *service) GetRevision(ctx context.Context, id, w string, revision int64) (Recipe, error) {
	return s.repo.GetRevision(ctx, id, w, revision)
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
	return s.repo.Update(ctx, in)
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
