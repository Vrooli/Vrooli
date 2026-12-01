package portability

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability"
	"google.golang.org/protobuf/proto"

	internal "nutrition-planner/internal/portability"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

// [REQ:PORT-003]
func TestMountedLegacyImportReviewsSourceAssertionsAndKeepsHistoryUndated(t *testing.T) {
	ctx := context.Background()
	f := mountTransfer(t)
	content, err := os.ReadFile("testdata/legacy-workspace.json")
	require.NoError(t, err)

	request := &v1.PreviewRecipesImportRequest{WorkspaceId: f.target.ID, ContentJson: string(content)}
	native, err := f.client.PreviewRecipesImport(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.False(t, native.Msg.Valid)
	request.LegacyPrototype = true
	preview, err := f.client.PreviewRecipesImport(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.True(t, preview.Msg.Valid)
	require.Equal(t, internal.LegacyFormat, preview.Msg.Format)
	require.EqualValues(t, 1, preview.Msg.SchemaVersion)
	require.EqualValues(t, 1, preview.Msg.RecipeCount)
	review := preview.Msg.LegacyReview
	require.NotEmpty(t, review.Fingerprint)
	require.Len(t, review.Recipes, 1)
	assertions := review.Recipes[0]
	require.NotNil(t, assertions.Reviewed)
	require.True(t, assertions.GetReviewed())
	require.True(t, assertions.Sample)
	require.Equal(t, "1", assertions.Servings)
	require.Equal(t, "123.4567890123456789", assertions.CaloriesPerServing)
	require.Equal(t, "0", assertions.ProteinPerServing)
	require.Equal(t, "1.05", assertions.CostPerServing)
	require.Equal(t, "12.5", assertions.EffortMinutes)
	require.Contains(t, review.Warnings, "Earlier breakfast: sample recipe values remain illustrative.")

	var template internal.LegacyWeekTemplate
	require.NoError(t, json.Unmarshal([]byte(review.WeekTemplateJson), &template))
	require.Len(t, template.Plan, 7)
	require.NotNil(t, template.Plan[0])
	require.Equal(t, "prototype-breakfast", *template.Plan[0])
	require.Equal(t, "Earlier breakfast", template.RecipeNames[*template.Plan[0]])
	require.Nil(t, template.Plan[1])
	require.Equal(t, []int{0}, template.Completed)
	require.Equal(t, []string{"pantry-oats"}, template.Checked)
	require.Equal(t, "omnivore", template.Profile.Diet)
	require.Equal(t, "everything", template.Profile.SuggestedPreset)
	require.Equal(t, "0.25", template.Profile.Priorities["cost"])
	recipes, err := f.recipes.List(ctx, f.target.ID)
	require.NoError(t, err)
	require.Empty(t, recipes, "preview is read-only")

	seed := `{"occurrences":[{"date":"2026-01-15","slotName":"dinner","mode":"flexible"}]}`
	_, err = f.plans.Apply(ctx, f.target.ID, 0, seed)
	require.NoError(t, err)
	planRevision, plan, err := f.plans.Get(ctx, f.target.ID)
	require.NoError(t, err)
	beforeShopping, err := f.shopping.(shopping.PortableRepository).PersistedState(ctx, f.target.ID)
	require.NoError(t, err)

	apply := &v1.ApplyRecipesImportRequest{
		WorkspaceId: f.target.ID, ExpectedWorkspaceRevision: f.target.Revision,
		ContentJson: string(content), LegacyPrototype: true, IdempotencyKey: "legacy-reviewed",
	}
	_, err = f.client.ApplyRecipesImport(ctx, connect.NewRequest(apply))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	apply.LegacyReviewFingerprint = review.Fingerprint
	edited := proto.CloneOf(apply)
	edited.ContentJson += "\n"
	_, err = f.client.ApplyRecipesImport(ctx, connect.NewRequest(edited))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	replacement := proto.CloneOf(apply)
	replacement.ConflictPolicy = "replace"
	_, err = f.client.ApplyRecipesImport(ctx, connect.NewRequest(replacement))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	imported, err := f.client.ApplyRecipesImport(ctx, connect.NewRequest(apply))
	require.NoError(t, err)
	require.EqualValues(t, 1, imported.Msg.RecipesApplied)
	replay, err := f.client.ApplyRecipesImport(ctx, connect.NewRequest(apply))
	require.NoError(t, err)
	require.True(t, proto.Equal(imported.Msg, replay.Msg))

	recipes, err = f.recipes.List(ctx, f.target.ID)
	require.NoError(t, err)
	require.Len(t, recipes, 1)
	item := recipes[0]
	require.Equal(t, "draft", item.Status)
	require.Equal(t, "legacy_import", item.SourceType)
	require.Equal(t, "https://example.com/original", item.SourceURL)
	require.Equal(t, "Copied verbatim from the prototype.", item.Notes)
	require.Contains(t, item.OriginalText, `"stockKey": "pantry-oats"`)
	require.Contains(t, item.OriginalText, `"allergens": []`)
	require.Contains(t, item.OriginalText, `"caloriesPerServing": "123.4567890123456789"`)
	require.Contains(t, item.OriginalText, `"reviewed": true`)
	require.Empty(t, item.AllergenEvidence)
	require.Equal(t, "1", item.CanonicalYield)
	require.Equal(t, []string{"milk"}, item.Groups)
	require.Equal(t, []string{"air_fryer"}, item.RequiredAppliances)
	require.Equal(t, []recipe.Ingredient{
		{ID: "oats", Name: "Oats", Amount: "1.125", Unit: "cup"},
		{ID: "milk", Name: "Milk", Amount: "unknown", Unit: "cup"},
	}, item.Ingredients)
	require.Equal(t, []string{"measure"}, item.Methods[0].Steps[1].DependsOn)
	require.Equal(t, []string{"oats", "milk"}, item.Methods[0].Steps[1].Inputs)
	require.Empty(t, item.Methods[0].Steps[1].Allocations)
	require.Nil(t, item.Methods[0].Steps[0].ActiveMinutes)
	require.Nil(t, item.Methods[0].Steps[0].PassiveMinutes)

	currentRevision, currentPlan, err := f.plans.Get(ctx, f.target.ID)
	require.NoError(t, err)
	require.Equal(t, planRevision, currentRevision)
	require.JSONEq(t, plan, currentPlan)
	currentShopping, err := f.shopping.(shopping.PortableRepository).PersistedState(ctx, f.target.ID)
	require.NoError(t, err)
	require.Equal(t, beforeShopping, currentShopping)
	exported, err := f.client.ExportRecipes(ctx, connect.NewRequest(&v1.ExportRecipesRequest{WorkspaceId: f.target.ID}))
	require.NoError(t, err)
	archive, err := internal.ImportRecipes([]byte(exported.Msg.ContentJson))
	require.NoError(t, err)
	require.Equal(t, item.OriginalText, archive.Recipes[0].OriginalText)
}
