package domains

import (
	"reflect"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

func TestCommandGroupsExposeFlatTypeCatalog(t *testing.T) {
	groups := CommandGroups(&cliapp.ScenarioApp{})
	if len(groups) != 1 || groups[0].Title != "Catalog" || len(groups[0].Commands) != 1 {
		t.Fatalf("command groups = %#v", groups)
	}
	if got := groups[0].Commands[0].Name; got != "types" {
		t.Fatalf("flat command = %q, want types", got)
	}
}

func TestSubcommandGroupsExposeAllGenerationTypes(t *testing.T) {
	groups := SubcommandGroups(&cliapp.ScenarioApp{})
	if len(groups) != 1 || groups[0].Name != "generate" {
		t.Fatalf("subcommand groups = %#v", groups)
	}
	got := make([]string, 0, len(groups[0].Subcommands))
	for _, command := range groups[0].Subcommands {
		got = append(got, command.Name)
	}
	want := []string{"users", "companies", "products", "orders", "custom"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("generate commands = %#v, want %#v", got, want)
	}
}
