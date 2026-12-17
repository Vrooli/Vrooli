package domains

import (
	"os"
	"path/filepath"
	"testing"

	"device-control/cli/browser/internal/appctx"

	"github.com/vrooli/cli-core/cliapp"
)

func TestManifestGroupsMatchRegisteredCommands(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, group := range CommandGroups(&appctx.Context{}) {
		for _, command := range group.Commands {
			registered[command.Name] = true
		}
	}
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "device-control-manifest-test", AllowAnonymous: true,
		ConfigDirEnvVars: []string{"DEVICE_CONTROL_MANIFEST_TEST_CONFIG"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEVICE_CONTROL_MANIFEST_TEST_CONFIG", t.TempDir())
	groups, err := SubcommandGroups(&appctx.Context{Core: app}, manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		for _, command := range group.Subcommands {
			registered[group.Name+" "+command.Name] = true
		}
	}
	for _, group := range manifest.FindGroup("browser").Groups {
		for _, command := range group.Commands {
			path := group.Name
			if !group.Flat {
				path += " " + command.Name
			}
			if !registered[path] {
				t.Errorf("manifest command %q has no registered dispatch command", path)
			}
		}
	}
}
