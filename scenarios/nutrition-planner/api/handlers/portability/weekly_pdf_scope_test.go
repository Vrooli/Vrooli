package portability

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability"

	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

func TestMountedWeeklyPDFPrintsOnlyTheSelectedWeek(t *testing.T) {
	ctx := t.Context()
	fixture := mountTransfer(t)
	createMeal := func(name, ingredient string) recipe.Recipe {
		t.Helper()
		meal, err := fixture.recipes.Create(ctx, recipe.CreateInput{
			WorkspaceID: fixture.source.ID, Name: name, CanonicalYield: "1", ServingUnit: "serving",
			Ingredients: []recipe.Ingredient{{ID: ingredient, Name: ingredient, Amount: "100", Unit: "g"}},
			Methods: []recipe.Method{{ID: "serve", Name: "Serve", PreparationMode: "ready_to_eat",
				Steps: []recipe.MethodStep{{ID: "portion", Instruction: "Portion the ingredient.", Inputs: []string{ingredient}}}}},
		})
		require.NoError(t, err)
		return meal
	}
	rice := createMeal("Café rice bowl", "Brown rice")
	millet := createMeal("Lemon millet bowl", "Millet")
	dinner := planning.Occurrence{Date: "2026-12-06", SlotName: "dinner", RecipeID: rice.ID, RecipeName: rice.Name, RecipeRevision: rice.Revision, Quantity: "1"}
	leftover := dinner
	leftover.Date, leftover.SlotName, leftover.Quantity = "2026-12-07", "lunch", "0.5"
	leftover.LeftoverSourceDate, leftover.LeftoverSourceSlot = dinner.Date, dinner.SlotName
	revision, err := fixture.plans.Apply(ctx, fixture.source.ID, 0, mustJSON(t, planning.Draft{
		Occurrences: []planning.Occurrence{dinner, leftover,
			{Date: dinner.Date, SlotName: "breakfast", Mode: "open"},
			{Date: dinner.Date, SlotName: "lunch", Mode: "open"},
			{Date: dinner.Date, SlotName: "snack", Mode: "open"},
			{Date: dinner.Date, SlotName: "late bite", Mode: "open"},
			{Date: dinner.Date, SlotName: "afternoon", Mode: "open"},
			{Date: "2026-12-08", SlotName: "dinner", RecipeID: millet.ID, RecipeName: millet.Name, RecipeRevision: millet.Revision, Quantity: "1"}},
		Unresolved: []planning.Unresolved{{Date: "2026-12-04", Code: "unresolved-first-week", Message: "First week evidence gap"}},
	}))
	require.NoError(t, err)
	download := func(from, to string) ([]byte, error) {
		response, err := fixture.client.ExportWeeklyPDF(ctx, connect.NewRequest(&v1.ExportWeeklyPDFRequest{
			WorkspaceId: fixture.source.ID, ExpectedRevision: revision, FromDate: from, ToDate: to, PageSize: "A4",
		}))
		if err != nil {
			return nil, err
		}
		require.Equal(t, revision, response.Msg.Revision)
		require.True(t, bytes.HasPrefix(response.Msg.Content, []byte("%PDF-")))
		return response.Msg.Content, nil
	}

	first, err := download("2026-11-30", "2026-12-06")
	require.NoError(t, err)
	second, err := download("2026-12-07", "2026-12-13")
	require.NoError(t, err)
	all, err := download("", "")
	require.NoError(t, err)
	for _, invalid := range [][]string{
		{"2026-12-07", ""}, {"", "2026-12-13"}, {"yesterday", "2026-12-13"}, {"2026-12-13", "2026-12-07"}, {"2026-12-07", "2026-12-14"},
	} {
		_, err := download(invalid[0], invalid[1])
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}

	extractor, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Log("pdftotext unavailable for PDF content assertions")
		return
	}
	extract := func(data []byte) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, extractor, "-layout", "-", "-")
		cmd.Stdin = bytes.NewReader(data)
		printed, err := cmd.Output()
		require.NoError(t, err)
		return string(printed)
	}
	firstText := extract(first)
	require.Contains(t, firstText, "2026-11-30 through 2026-12-06")
	require.Contains(t, firstText, "Café rice bowl")
	require.Contains(t, firstText, "Brown rice")
	require.Contains(t, firstText, "Need 150 g")
	require.Contains(t, firstText, "Planned portions: 1 serving")
	require.Contains(t, firstText, "Planned batch yield: 1.5 servings")
	require.Contains(t, firstText, "Reserve 0.5 servings for 2026-12-07 lunch (linked meal outside menu dates)")
	require.Contains(t, firstText, "First week evidence gap")
	require.NotContains(t, firstText, "Lemon millet bowl")
	position := -1
	for _, row := range []string{"breakfast · Open slot", "lunch · Open slot", "dinner · Café rice bowl", "snack · Open slot", "afternoon · Open slot", "late bite · Open slot"} {
		next := strings.Index(firstText, row)
		require.Greater(t, next, position, "printed order for %s", row)
		position = next
	}

	secondText := extract(second)
	require.Contains(t, secondText, "2026-12-07 through 2026-12-13")
	require.Contains(t, secondText, "Leftovers from 2026-12-06")
	require.Contains(t, secondText, "Lemon millet bowl")
	require.Contains(t, secondText, "Planned portions: 0.5 servings")
	require.Contains(t, secondText, "Millet")
	require.Contains(t, secondText, "Need 100 g")
	require.NotContains(t, secondText, "Brown rice")
	require.NotContains(t, secondText, "First week evidence gap")

	globalText := extract(all)
	require.Contains(t, globalText, "All saved plan dates")
	require.Contains(t, globalText, "Brown rice")
	require.Contains(t, globalText, "Need 150 g")
	require.Contains(t, globalText, "Millet")
	require.Contains(t, globalText, "Need 100 g")
}
