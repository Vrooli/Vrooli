// Package planeligibility assesses saved meals without editing their plan or recipe history.
package planeligibility

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
)

type RecipeRevisions interface {
	GetRevision(ctx context.Context, recipeID, workspaceID string, revision int64) (recipe.Recipe, error)
}

type MealIntakes interface {
	List(ctx context.Context, workspaceID, from, through string) ([]nutrition.MealIntake, error)
}

type PreparedIntakes interface {
	ActiveSlots(context.Context, string, string, string) (map[planning.MealSlotKey]bool, error)
}

type Scanner struct {
	Recipes  RecipeRevisions
	Intakes  MealIntakes
	Prepared PreparedIntakes
}

type Request struct {
	WorkspaceID string
	// Today is the caller's authoritative planner-local YYYY-MM-DD date.
	Today       string
	Occurrences []planning.Occurrence
	// Omit Current to assess the saved plan against only Proposed.
	Current  *eligibility.Profile
	Proposed eligibility.Profile
}

type Finding struct {
	Slot       planning.MealSlotKey
	Recipe     planning.RecipeVersion
	RecipeName string
	Locked     bool
	Status     eligibility.Status
	// PreviousStatus is empty when the request omitted Current.
	PreviousStatus eligibility.Status
	Reasons        []eligibility.Reason
}

func (f Finding) NewlyAffected() bool {
	return f.PreviousStatus == eligibility.Eligible
}

type assessment struct {
	name           string
	status         eligibility.Status
	previousStatus eligibility.Status
	reasons        []eligibility.Reason
}

// Scan reports affected future assigned slots in date and slot order. Any
// recorded intake makes a slot historical, including partially logged meals.
func (s Scanner) Scan(ctx context.Context, request Request) ([]Finding, error) {
	if request.WorkspaceID == "" {
		return nil, errors.New("workspace ID is required")
	}
	if today, err := time.Parse(time.DateOnly, request.Today); err != nil || today.Format(time.DateOnly) != request.Today {
		return nil, fmt.Errorf("invalid local planning date %q", request.Today)
	}

	future := make([]planning.Occurrence, 0, len(request.Occurrences))
	for _, meal := range request.Occurrences {
		if meal.RecipeID != "" && meal.Date >= request.Today {
			future = append(future, meal)
		}
	}
	if len(future) == 0 {
		return nil, nil
	}
	if s.Recipes == nil || s.Intakes == nil {
		return nil, errors.New("recipe revision and meal intake readers are required")
	}
	slices.SortStableFunc(future, func(a, b planning.Occurrence) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.Key().Slot, b.Key().Slot))
	})

	logged, err := s.Intakes.List(ctx, request.WorkspaceID, request.Today, future[len(future)-1].Date)
	if err != nil {
		return nil, fmt.Errorf("read recorded meals for plan review: %w", err)
	}
	recorded := make(map[planning.MealSlotKey]bool, len(logged))
	if s.Prepared != nil {
		active, err := s.Prepared.ActiveSlots(ctx, request.WorkspaceID, request.Today, future[len(future)-1].Date)
		if err != nil {
			return nil, fmt.Errorf("read prepared intakes for plan review: %w", err)
		}
		for key := range active {
			recorded[key] = true
		}
	}
	for _, meal := range logged {
		recorded[(planning.Occurrence{Date: meal.Date, SlotName: meal.SlotName}).Key()] = true
	}
	cache := make(map[planning.RecipeVersion]assessment)
	var findings []Finding
	for _, meal := range future {
		if recorded[meal.Key()] {
			continue
		}
		version := meal.RecipeVersion()
		result, ok := cache[version]
		if !ok {
			result, err = s.assess(ctx, request, version)
			if err != nil {
				return nil, err
			}
			cache[version] = result
		}
		if result.status == eligibility.Eligible {
			continue
		}
		name := result.name
		if name == "" {
			name = meal.RecipeName
		}
		findings = append(findings, Finding{
			Slot: meal.Key(), Recipe: version, RecipeName: name, Locked: meal.Locked,
			Status: result.status, PreviousStatus: result.previousStatus, Reasons: slices.Clone(result.reasons),
		})
	}
	return findings, nil
}

func (s Scanner) assess(ctx context.Context, request Request, version planning.RecipeVersion) (assessment, error) {
	if version.Revision <= 0 {
		return unavailable(request.Current, "recipe_revision_unpinned"), nil
	}
	item, err := s.Recipes.GetRevision(ctx, version.ID, request.WorkspaceID, version.Revision)
	if err != nil {
		var notFound recipe.ErrNotFound
		var forbidden recipe.ErrForbidden
		if errors.As(err, &notFound) || errors.As(err, &forbidden) {
			return unavailable(request.Current, "recipe_revision_unavailable"), nil
		}
		return assessment{}, fmt.Errorf("read pinned recipe for plan review: %w", err)
	}
	if item.ID != version.ID || item.Revision != version.Revision || item.WorkspaceID != request.WorkspaceID {
		return unavailable(request.Current, "recipe_revision_unavailable"), nil
	}
	candidate := CandidateEvidence(item)
	proposed := eligibility.Evaluate(request.Proposed, candidate)
	result := assessment{name: item.Name, status: proposed.Status}
	if proposed.Status != eligibility.Eligible {
		result.reasons = distinctReasons(proposed.Reasons)
		if request.Current != nil {
			result.previousStatus = eligibility.Evaluate(*request.Current, candidate).Status
		}
	}
	return result, nil
}

func unavailable(current *eligibility.Profile, code string) assessment {
	result := assessment{
		status: eligibility.NeedsInformation,
		reasons: []eligibility.Reason{{
			Code: code, Reference: "plan.recipe_revision", Message: "The saved recipe revision could not be checked.",
		}},
	}
	if current != nil {
		result.previousStatus = result.status
	}
	return result
}

func distinctReasons(reasons []eligibility.Reason) []eligibility.Reason {
	type identity struct{ code, rule, reference, method string }
	seen := make(map[identity]bool, len(reasons))
	var out []eligibility.Reason
	for _, reason := range reasons {
		// The evaluator repeats recipe-level facts for each method assessment.
		switch reason.Code {
		case "excluded_group", "allergen_present", "allergen_evidence_unknown":
			reason.MethodID = ""
		}
		key := identity{reason.Code, reason.Rule, reason.Reference, reason.MethodID}
		if !seen[key] {
			seen[key] = true
			out = append(out, reason)
		}
	}
	return out
}

// ProfileEvidence adapts persisted profile inputs for the shared evaluator.
func ProfileEvidence(saved profile.Profile) eligibility.Profile {
	var functions []string
	for _, device := range saved.KitchenDevices {
		functions = append(functions, device.Capabilities...)
	}
	return eligibility.Profile{
		Revision: saved.Revision, ExcludedGroups: append(slices.Clone(saved.ActiveRules), saved.ExcludedGroups...),
		Allergies: saved.Allergies, Appliances: saved.Appliances, Cookware: saved.Cookware, Tools: saved.Tools, DeviceFunctions: functions,
	}
}

// CandidateEvidence adapts the exact recipe revision and its preparation methods.
func CandidateEvidence(item recipe.Recipe) eligibility.Candidate {
	evidence := make(map[string]eligibility.EvidenceState, len(item.AllergenEvidence))
	for allergen, state := range item.AllergenEvidence {
		evidence[allergen] = eligibility.EvidenceState(state)
	}
	methods := make([]eligibility.Method, 0, len(item.Methods))
	for _, method := range item.Methods {
		methods = append(methods, eligibility.Method{
			ID: method.ID, Name: method.Name, PreparationMode: method.PreparationMode,
			RequiredAppliances: method.RequiredAppliances, RequiredCookware: method.RequiredCookware,
			RequiredTools: method.RequiredTools, RequiredDeviceFunctions: method.RequiredDeviceFunctions,
		})
	}
	return eligibility.Candidate{Revision: item.Revision, Groups: item.Groups, AllergenEvidence: evidence, Methods: methods}
}
