package apis

import (
	"fmt"
	"os"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func runSnippets(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis snippets")
	language := fs.String("language", "", "Filter by language")
	framework := fs.String("framework", "", "Filter by framework")
	snippetType := fs.String("type", "", "Filter by snippet type")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis snippets <api-id> [--language L] [--framework F] [--type T]")
	}
	id := fs.Arg(0)
	query := support.BuildQuery(map[string]string{
		"language":  *language,
		"framework": *framework,
		"type":      *snippetType,
	})
	raw, err := core.Get("/apis/"+id+"/snippets", query)
	if err != nil {
		return err
	}
	var env support.SnippetsEnvelope
	if err := support.Decode(raw, &env); err != nil {
		return err
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Snippets for %s: %d", id, env.Count)},
		ResultsHeading: "Snippets",
		Results:        snippetRows(env.Snippets),
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runAddSnippet(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis add-snippet")
	bodyFile := fs.String("body-file", "", "Path to JSON file describing the new snippet")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis add-snippet <api-id> --body-file PATH")
	}
	id := fs.Arg(0)
	body, err := support.ReadJSONFile(*bodyFile, true)
	if err != nil {
		return err
	}
	raw, err := core.Request("POST", "/apis/"+id+"/snippets", nil, body)
	if err != nil {
		return err
	}
	var snippet support.Snippet
	if err := support.Decode(raw, &snippet); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Created snippet %s on API %s", snippet.ID, id)},
		Changes:     []string{fmt.Sprintf("POST /apis/%s/snippets", id)},
		NextCommand: []string{fmt.Sprintf("%s snippets get %s", support.CLIName, snippet.ID)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runRecipes(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis recipes")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis recipes <api-id>")
	}
	id := fs.Arg(0)
	raw, err := core.Get("/apis/"+id+"/recipes", nil)
	if err != nil {
		return err
	}
	var env support.RecipesEnvelope
	if err := support.Decode(raw, &env); err != nil {
		return err
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Recipes for %s: %d", id, env.Count)},
		ResultsHeading: "Recipes",
		Results:        recipeRows(env.Recipes),
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runAddRecipe(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis add-recipe")
	bodyFile := fs.String("body-file", "", "Path to JSON file describing the new recipe")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis add-recipe <api-id> --body-file PATH")
	}
	id := fs.Arg(0)
	body, err := support.ReadJSONFile(*bodyFile, true)
	if err != nil {
		return err
	}
	raw, err := core.Request("POST", "/apis/"+id+"/recipes", nil, body)
	if err != nil {
		return err
	}
	var recipe support.Recipe
	if err := support.Decode(raw, &recipe); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Created recipe %s on API %s", recipe.ID, id)},
		Changes:     []string{fmt.Sprintf("POST /apis/%s/recipes", id)},
		NextCommand: []string{fmt.Sprintf("%s recipes get %s", support.CLIName, recipe.ID)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}
