package portability

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability"
	"nutrition-planner/internal/recipe"
)

func TestRecipePDFExportPinsRevisionMethodAndServingScale(t *testing.T) {
	h := checkpointHandler(t)
	ctx := context.Background()
	first, err := h.recipes.Create(ctx, recipe.CreateInput{
		ID: "pdf-recipe", WorkspaceID: "w1", Name: "Café soup", CanonicalYield: "3", ServingUnit: "bowls",
		Notes: "Keep the pot covered.", OriginalText: "Original capture of the r1 soup.",
		Ingredients: []recipe.Ingredient{{ID: "oil", Name: "Olive oil", Amount: "30", Unit: "g"}},
		Methods: []recipe.Method{
			{ID: "oven", Name: "Oven version", Steps: []recipe.MethodStep{{ID: "bake", Instruction: "Bake it."}}},
			{ID: "stovetop", Name: "Stovetop version", Steps: []recipe.MethodStep{
				{ID: "mix", Title: "Mix the base", Instruction: "Stir for ½ minute.", Outputs: []string{"mixed-base"}, Allocations: []recipe.IngredientAllocation{{IngredientID: "oil", Amount: "20"}}},
				{ID: "finish", Title: "Finish", Inputs: []string{"mixed-base"}, Outputs: []string{"soup"}, Allocations: []recipe.IngredientAllocation{{IngredientID: "oil", Amount: "10"}}},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.recipes.Update(ctx, recipe.UpdateInput{ID: first.ID, WorkspaceID: "w1", ExpectedRevision: first.Revision, Name: "Newer revision", CanonicalYield: "4"}); err != nil {
		t.Fatal(err)
	}

	input := &v1.ExportRecipePDFRequest{WorkspaceId: "w1", RecipeId: first.ID, RecipeRevision: first.Revision, MethodId: "stovetop", DisplayYield: "2", PageSize: "LETTER"}
	out, err := h.ExportRecipePDF(ctx, connect.NewRequest(input))
	if err != nil {
		t.Fatal(err)
	}
	if out.Msg.Revision != first.Revision || !strings.HasSuffix(out.Msg.Filename, "-r1.pdf") || !bytes.Contains(out.Msg.Content, []byte("/MediaBox [0 0 612.00 792.00]")) {
		t.Fatalf("unexpected export response: rev %d, filename %q", out.Msg.Revision, out.Msg.Filename)
	}
	latest, err := h.ExportRecipePDF(ctx, connect.NewRequest(&v1.ExportRecipePDFRequest{WorkspaceId: "w1", RecipeId: first.ID}))
	if err != nil || latest.Msg.Revision != 2 {
		t.Fatalf("latest export = %v, %v", latest, err)
	}
	input.MethodId = "nonexistent"
	if _, err := h.ExportRecipePDF(ctx, connect.NewRequest(input)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid method response = %v", err)
	}

	t.Run("searchable print content", func(t *testing.T) {
		extractor, err := exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("Poppler PDF text extractor is unavailable")
		}
		cmd := exec.Command(extractor, "-layout", "-", "-")
		cmd.Stdin = bytes.NewReader(out.Msg.Content)
		raw, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		content := string(raw)
		for _, required := range []string{
			"Café soup", "Yield · 2 bowls", "Base recipe · 3 bowls", "20 g · Olive oil", "Stovetop version",
			"Step & dependencies", "Ingredient allocations / inputs", "Named outputs", "After 1",
			"13.333333 g", "6.666666 g", "mixed base (from step 1)", "Stir for ½ minute.", "Page 1 of",
			"Keep the pot covered.", "Original source text", "Original capture of the r1 soup.",
		} {
			if !strings.Contains(content, required) {
				t.Errorf("PDF is missing %q", required)
			}
		}
		for _, excluded := range []string{"Newer revision", "Oven version"} {
			if strings.Contains(content, excluded) {
				t.Errorf("PDF includes %q", excluded)
			}
		}
	})
}
