package forge

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
)

func recipesCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "recipes", Description: "Inspect the reviewed transformation recipe catalog", Subcommands: []cliapp.Command{
		{Name: "list", Description: "List recipes", Usage: "resource-model-forge recipes list [--catalog PATH] [--json]", Run: func(args []string) error { return runRecipesList(deps, args) }},
		{Name: "show", Description: "Show one recipe in full", Usage: "resource-model-forge recipes show <id> [--catalog PATH] [--json]", Run: func(args []string) error { return runRecipesShow(deps, args) }},
		{Name: "validate", Description: "Validate the recipe catalog", Usage: "resource-model-forge recipes validate [--catalog PATH] [--json]", Run: func(args []string) error { return runRecipesValidate(deps, args) }},
	}}
}

func runRecipesList(deps Deps, args []string) error {
	fs := flag.NewFlagSet("recipes list", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	catalogPath := fs.String("catalog", "", "Optional catalog file")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("recipes list accepts no positional arguments")
	}
	cat, err := loadCatalog(*catalogPath)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, cat)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-26s %-14s %-16s %s\n", "ID", "KIND", "ENGINE", "OUTPUT"); err != nil {
		return err
	}
	for _, id := range cat.SortedRecipeIDs() {
		recipe := cat.Recipes[id]
		if _, err := fmt.Fprintf(deps.Stdout, "%-26s %-14s %-16s %s/%s\n", recipe.ID, recipe.Kind, recipe.Engine, recipe.Outputs.Kind, recipe.Outputs.Format); err != nil {
			return err
		}
	}
	return nil
}

func runRecipesShow(deps Deps, args []string) error {
	fs := flag.NewFlagSet("recipes show", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	catalogPath := fs.String("catalog", "", "Optional catalog file")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("recipes show requires exactly one recipe id")
	}
	cat, err := loadCatalog(*catalogPath)
	if err != nil {
		return err
	}
	recipe, err := cat.Resolve(fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, recipe)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%s\n", recipe.DisplayName); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "id: %s\nkind: %s\nengine: %s\n\n%s\n\n", recipe.ID, recipe.Kind, recipe.Engine, recipe.Description); err != nil {
		return err
	}
	if len(recipe.WhenToUse) > 0 {
		if _, err := fmt.Fprintln(deps.Stdout, "Use when:"); err != nil {
			return err
		}
		for _, item := range recipe.WhenToUse {
			if _, err := fmt.Fprintf(deps.Stdout, "  - %s\n", item); err != nil {
				return err
			}
		}
	}
	if len(recipe.NotFor) > 0 {
		if _, err := fmt.Fprintln(deps.Stdout, "Not for:"); err != nil {
			return err
		}
		for _, item := range recipe.NotFor {
			if _, err := fmt.Fprintf(deps.Stdout, "  - %s\n", item); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintf(deps.Stdout, "\nParameters:\n  %s\n", formatParameters(recipe.Parameters)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "\nOutput: %s/%s\nTools: %s\n", recipe.Outputs.Kind, recipe.Outputs.Format, strings.Join(recipe.Requirements.Tools, ", ")); err != nil {
		return err
	}
	if recipe.Evaluation.Required {
		if _, err := fmt.Fprintf(deps.Stdout, "Evaluation: %s (min delta %.4g)\n", recipe.Evaluation.PrimaryMetric, recipe.Evaluation.MinDelta); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(deps.Stdout, "Rights: %s\n", recipe.Rights.Redistribution); err != nil {
		return err
	}
	for _, obligation := range recipe.Rights.Obligations {
		if _, err := fmt.Fprintf(deps.Stdout, "  - %s\n", obligation); err != nil {
			return err
		}
	}
	return nil
}

func runRecipesValidate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("recipes validate", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	catalogPath := fs.String("catalog", "", "Optional catalog file")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("recipes validate accepts no positional arguments")
	}
	cat, err := loadCatalog(*catalogPath)
	if err != nil {
		return err
	}
	if err := modelvariant.ValidateCatalog(cat); err != nil {
		return err
	}
	report := map[string]any{"status": "pass", "recipes": len(cat.Recipes), "ids": cat.SortedRecipeIDs()}
	if *asJSON {
		return writeJSON(deps.Stdout, report)
	}
	_, err = fmt.Fprintf(deps.Stdout, "recipe catalog: %d recipes, all valid\n", len(cat.Recipes))
	return err
}

func formatParameters(p modelvariant.RecipeParameters) string {
	parts := []string{}
	add := func(name string, value any) { parts = append(parts, fmt.Sprintf("%s=%v", name, value)) }
	if p.Quantization != "" {
		add("quantization", p.Quantization)
	}
	if p.Rank != 0 {
		add("rank", p.Rank)
	}
	if p.Alpha != 0 {
		add("alpha", p.Alpha)
	}
	if p.Dropout != 0 {
		add("dropout", p.Dropout)
	}
	if p.Epochs != 0 {
		add("epochs", p.Epochs)
	}
	if p.LearningRate != 0 {
		add("learning_rate", p.LearningRate)
	}
	if p.BatchSize != 0 {
		add("batch_size", p.BatchSize)
	}
	if p.GradientAccumulation != 0 {
		add("gradient_accumulation", p.GradientAccumulation)
	}
	if p.MaxSeqLen != 0 {
		add("max_seq_len", p.MaxSeqLen)
	}
	if len(p.TargetModules) > 0 {
		add("target_modules", strings.Join(p.TargetModules, ","))
	}
	if p.Resolution != 0 {
		add("resolution", p.Resolution)
	}
	if p.Architecture != "" {
		add("architecture", p.Architecture)
	}
	if p.QuantizationBits != 0 {
		add("quantization_bits", p.QuantizationBits)
	}
	if p.RecipeConfig != "" {
		add("recipe_config", p.RecipeConfig)
	}
	if len(p.ScoreTargets) > 0 {
		add("score_targets", strings.Join(p.ScoreTargets, ","))
	}
	if p.KLWeight != 0 {
		add("kl_weight", p.KLWeight)
	}
	if p.MaxSteps != 0 {
		add("max_steps", p.MaxSteps)
	}
	if p.Strength != 0 {
		add("strength", p.Strength)
	}
	if p.Seed != 0 {
		add("seed", p.Seed)
	}
	if len(parts) == 0 {
		return "(none)"
	}
	return strings.Join(parts, " ")
}
