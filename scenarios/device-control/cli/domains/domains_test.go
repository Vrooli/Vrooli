package domains

import (
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

func TestStudioLauncher(t *testing.T) {
	groups := CommandGroups(&cliapp.ScenarioApp{})
	if len(groups) != 1 || len(groups[0].Commands) != 1 || groups[0].Commands[0].Name != "studio" {
		t.Fatal("Studio opener command is missing")
	}
}

func TestSubcommandGroups(t *testing.T) {
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := SubcommandGroups(&cliapp.ScenarioApp{}, manifest)
	if err != nil {
		t.Fatal(err)
	}
	verify := false
	for _, g := range groups {
		if g.Name == "" || len(g.Subcommands) == 0 {
			t.Fatal("empty CLI command group")
		}
		if g.Name == "verify" {
			verify = true
			for _, cmd := range g.Subcommands {
				if cmd.Unavailable() != "" || cmd.NeedsAPI {
					t.Errorf("verify %s is unavailable without TCP discovery", cmd.Name)
				}
			}
		}
	}
	if !verify {
		t.Fatal("private website verification command is missing")
	}
}
