package planeligibility_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planeligibility"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

type observedRevisions struct {
	planeligibility.RecipeRevisions
	calls map[planning.RecipeVersion]int
}

func (r observedRevisions) GetRevision(ctx context.Context, id, workspaceID string, revision int64) (recipe.Recipe, error) {
	r.calls[planning.RecipeVersion{ID: id, Revision: revision}]++
	return r.RecipeRevisions.GetRevision(ctx, id, workspaceID, revision)
}

// This fixture uses the real plan, recipe revision, and meal intake readers.
func TestScanPinnedFutureMealsAgainstProposedProfile(t *testing.T) {
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "plan-eligibility.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), planning.Schema(), nutrition.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	w, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Review fixture", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	methods := []recipe.Method{
		{ID: "assemble", Name: "Assemble", PreparationMode: "assembly"},
		{ID: "ready", Name: "Serve as is", PreparationMode: "ready_to_eat"},
	}
	absent, present := string(eligibility.DeclaredAbsent), string(eligibility.DeclaredPresent)
	add := func(id, name string, groups []string, evidence map[string]string) recipe.Recipe {
		t.Helper()
		item, err := recipes.Create(ctx, recipe.CreateInput{
			ID: id, WorkspaceID: w.ID, Name: name, Groups: groups, Methods: methods, AllergenEvidence: evidence,
		})
		require.NoError(t, err)
		return item
	}
	soy := add("soy", "Pinned tofu bowl", []string{"soy"}, map[string]string{"soy": present, "milk": absent})
	updated, err := recipes.Update(ctx, recipe.UpdateInput{
		WorkspaceID: w.ID, ID: soy.ID, ExpectedRevision: soy.Revision, Name: "Edited tofu bowl", Methods: methods,
		AllergenEvidence: map[string]string{"soy": absent, "milk": absent},
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Revision)

	unknown := add("unknown", "Unverified lunch", nil, map[string]string{"milk": absent})
	already := add("already", "Existing conflict", nil, map[string]string{"soy": absent, "milk": present})
	recorded := add("recorded", "Partially eaten tofu", nil, map[string]string{"soy": present, "milk": absent})
	past := add("past", "Past tofu", nil, map[string]string{"soy": present, "milk": absent})
	meat := add("meat", "Roasted meat", []string{"meat"}, map[string]string{"soy": absent, "milk": absent})
	now := clock.Now()
	date := func(days int) string { return now.AddDate(0, 0, days).Format(time.DateOnly) }
	at := func(days int, slot string, recipe recipe.Recipe) planning.Occurrence {
		return planning.Occurrence{
			Date: date(days), SlotName: slot, Mode: "flexible", Quantity: "1",
			RecipeID: recipe.ID, RecipeName: recipe.Name, RecipeRevision: recipe.Revision,
		}
	}
	locked := at(1, "dinner", soy)
	locked.Locked = true
	missing := at(8, "snack", soy)
	missing.RecipeRevision = 99
	unpinned := at(8, "lunch", soy)
	unpinned.RecipeRevision = 0
	invalid := at(8, "dinner", soy)
	invalid.RecipeRevision = -1
	plans := planning.NewSQLiteRepository(db, clock)
	input := planning.Draft{Occurrences: []planning.Occurrence{
		at(7, "lunch", updated), invalid, at(9, "lunch", unknown), locked,
		at(1, "breakfast", soy), at(0, "dinner", recorded), at(-1, "dinner", past),
		at(1, "lunch", already), unpinned, at(10, "dinner", meat), missing,
		{Date: date(10), Mode: "open"}, {Date: date(10), SlotName: "lunch", Mode: "social"},
	}}
	raw, err := json.Marshal(input)
	require.NoError(t, err)
	revision, err := plans.Apply(ctx, w.ID, 0, string(raw))
	require.NoError(t, err)
	intakes := nutrition.NewMealIntakeRepository(db)
	half, err := decimalx.Parse("0.5")
	require.NoError(t, err)
	require.NoError(t, intakes.Set(ctx, w.ID, revision, nutrition.MealIntake{
		Date: date(0), SlotName: "dinner", RecipeID: recorded.ID, RecipeRevision: recorded.Revision,
		Quantity: half, RemainingQuantity: half,
	}))
	_, before, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	intakeBefore, err := intakes.List(ctx, w.ID, date(-1), date(10))
	require.NoError(t, err)
	require.Len(t, intakeBefore, 1)
	var saved planning.Draft
	require.NoError(t, json.Unmarshal([]byte(before), &saved))
	// Traversal order cannot depend on repository order.
	for i, j := 0, len(saved.Occurrences)-1; i < j; i, j = i+1, j-1 {
		saved.Occurrences[i], saved.Occurrences[j] = saved.Occurrences[j], saved.Occurrences[i]
	}
	current := profile.Profile{WorkspaceID: w.ID, Revision: 1, Preset: "everything", Allergies: []string{"milk"}}
	proposed, err := profile.Propose(current, profile.ApplyInput{
		WorkspaceID: w.ID, Preset: "vegetarian", ExcludedGroups: []string{"soy"}, Allergies: []string{"milk", "soy"},
	})
	require.NoError(t, err)
	baseline := planeligibility.ProfileEvidence(current)
	revisions := observedRevisions{recipes, map[planning.RecipeVersion]int{}}
	scanner := planeligibility.Scanner{Recipes: revisions, Intakes: intakes}
	findings, err := scanner.Scan(ctx, planeligibility.Request{
		WorkspaceID: w.ID, Today: date(0), Occurrences: saved.Occurrences, Current: &baseline,
		Proposed: planeligibility.ProfileEvidence(proposed),
	})
	require.NoError(t, err)
	require.Len(t, findings, 8)
	require.Equal(t, []planning.MealSlotKey{
		{Date: date(1), Slot: "breakfast"}, {Date: date(1), Slot: "dinner"}, {Date: date(1), Slot: "lunch"},
		{Date: date(8), Slot: "dinner"}, {Date: date(8), Slot: "lunch"}, {Date: date(8), Slot: "snack"},
		{Date: date(9), Slot: "lunch"}, {Date: date(10), Slot: "dinner"},
	}, findingSlots(findings))
	require.False(t, findings[0].Locked)
	require.True(t, findings[1].Locked)
	require.Equal(t, "Pinned tofu bowl", findings[1].RecipeName)
	require.Equal(t, planning.RecipeVersion{ID: soy.ID, Revision: soy.Revision}, findings[1].Recipe)
	require.True(t, findings[1].NewlyAffected())
	require.Equal(t, eligibility.Ineligible, findings[1].Status)
	require.Equal(t, []string{"excluded_group", "allergen_present"}, findingCodes(findings[1]))
	require.Empty(t, findings[1].Reasons[0].MethodID)
	require.False(t, findings[2].NewlyAffected())
	require.Equal(t, eligibility.Ineligible, findings[2].PreviousStatus)
	for _, finding := range findings[3:6] {
		require.Equal(t, eligibility.NeedsInformation, finding.Status)
		require.Equal(t, eligibility.NeedsInformation, finding.PreviousStatus)
		require.False(t, finding.NewlyAffected())
	}
	require.Equal(t, []string{"recipe_revision_unpinned"}, findingCodes(findings[3]))
	require.Equal(t, []string{"recipe_revision_unpinned"}, findingCodes(findings[4]))
	require.Equal(t, []string{"recipe_revision_unavailable"}, findingCodes(findings[5]))
	require.True(t, findings[6].NewlyAffected())
	require.Equal(t, eligibility.NeedsInformation, findings[6].Status)
	require.Equal(t, []string{"allergen_evidence_unknown"}, findingCodes(findings[6]))
	require.Equal(t, "meat", findings[7].Reasons[0].Rule)
	require.Equal(t, []string{"excluded_group"}, findingCodes(findings[7]))
	require.Equal(t, map[planning.RecipeVersion]int{
		{ID: soy.ID, Revision: soy.Revision}: 1, {ID: soy.ID, Revision: updated.Revision}: 1,
		{ID: soy.ID, Revision: 99}: 1, {ID: already.ID, Revision: already.Revision}: 1,
		{ID: unknown.ID, Revision: unknown.Revision}: 1, {ID: meat.ID, Revision: meat.Revision}: 1,
	}, revisions.calls)
	afterRevision, after, err := plans.Get(ctx, w.ID)
	require.NoError(t, err)
	require.Equal(t, revision, afterRevision)
	require.Equal(t, before, after)
	intakeAfter, err := intakes.List(ctx, w.ID, date(-1), date(10))
	require.NoError(t, err)
	require.Equal(t, intakeBefore, intakeAfter)
}

func findingSlots(findings []planeligibility.Finding) []planning.MealSlotKey {
	var slots []planning.MealSlotKey
	for _, finding := range findings {
		slots = append(slots, finding.Slot)
	}
	return slots
}

func findingCodes(finding planeligibility.Finding) []string {
	var codes []string
	for _, reason := range finding.Reasons {
		codes = append(codes, reason.Code)
	}
	return codes
}

type revisionReaderFunc func(context.Context, string, string, int64) (recipe.Recipe, error)

func (f revisionReaderFunc) GetRevision(ctx context.Context, id, workspace string, revision int64) (recipe.Recipe, error) {
	return f(ctx, id, workspace, revision)
}

type intakeReaderFunc func(context.Context, string, string, string) ([]nutrition.MealIntake, error)

func (f intakeReaderFunc) List(ctx context.Context, workspace, from, to string) ([]nutrition.MealIntake, error) {
	return f(ctx, workspace, from, to)
}

func TestScanPropagatesUnavailableEvidenceReaders(t *testing.T) {
	ctx := context.Background()
	request := planeligibility.Request{WorkspaceID: "w", Today: "2026-11-30", Occurrences: []planning.Occurrence{{
		Date: "2026-12-10", RecipeID: "a", RecipeRevision: 1,
	}}}
	failure := errors.New("storage unavailable")
	reader := revisionReaderFunc(func(context.Context, string, string, int64) (recipe.Recipe, error) {
		return recipe.Recipe{}, failure
	})
	scanner := planeligibility.Scanner{Recipes: reader, Intakes: intakeReaderFunc(func(context.Context, string, string, string) ([]nutrition.MealIntake, error) {
		return nil, failure
	})}
	findings, err := scanner.Scan(ctx, request)
	require.ErrorIs(t, err, failure)
	require.Contains(t, err.Error(), "recorded meals")
	require.Empty(t, findings)

	scanner.Intakes = intakeReaderFunc(func(_ context.Context, workspace, from, to string) ([]nutrition.MealIntake, error) {
		require.Equal(t, "w", workspace)
		require.Equal(t, "2026-11-30", from)
		require.Equal(t, "2026-12-10", to)
		return nil, nil
	})
	findings, err = scanner.Scan(ctx, request)
	require.ErrorIs(t, err, failure)
	require.Contains(t, err.Error(), "pinned recipe")
	require.Empty(t, findings)

	// A broken revision reader must not lend evidence from another workspace.
	scanner.Recipes = revisionReaderFunc(func(context.Context, string, string, int64) (recipe.Recipe, error) {
		return recipe.Recipe{ID: "a", WorkspaceID: "foreign", Revision: 1, Name: "Foreign recipe"}, nil
	})
	findings, err = scanner.Scan(ctx, request)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	require.Empty(t, findings[0].RecipeName)
	require.Empty(t, findings[0].PreviousStatus)
	require.Equal(t, []string{"recipe_revision_unavailable"}, findingCodes(findings[0]))
}

func TestEmptyPlanNeedsNoEvidenceReads(t *testing.T) {
	scanner := planeligibility.Scanner{}
	findings, err := scanner.Scan(context.Background(), planeligibility.Request{WorkspaceID: "w", Today: "2026-11-30"})
	require.NoError(t, err)
	require.Empty(t, findings)
	_, err = scanner.Scan(context.Background(), planeligibility.Request{WorkspaceID: "w", Today: "2026-02-30"})
	require.ErrorContains(t, err, "invalid local planning date")
}
