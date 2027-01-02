package domains

import (
	"os"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

func testApp(t *testing.T) *cliapp.ScenarioApp {
	t.Helper()
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "deployment-manager-test", Version: "test", DefaultHTTPTimeout: time.Second, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestCommandGroupsRegisterDeploymentCommands(t *testing.T) {
	registered := map[string]bool{}
	for _, group := range CommandGroups(testApp(t), testManifest(t)) {
		if group.Title == "" || len(group.Commands) == 0 {
			t.Errorf("incomplete command group: %#v", group)
		}
		for _, command := range group.Commands {
			registered[command.Name] = command.Run != nil || command.RunCtx != nil
		}
	}
	for _, name := range []string{"money", "deploy-desktop", "android-validate", "bundle", "profile"} {
		if !registered[name] {
			t.Errorf("missing handler for %q", name)
		}
	}
}

func testManifest(t *testing.T) []byte {
	manifest, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}
func TestSubcommandGroupsLoadManifest(t *testing.T) {
	groups := SubcommandGroups(testApp(t), testManifest(t))
	if len(groups) != 10 {
		t.Fatalf("subcommand group count = %d", len(groups))
	}
	for _, group := range groups {
		if group.Name == "" {
			t.Errorf("unnamed subcommand group: %#v", group)
		}
	}
}

func TestNoRetiredCommands(t *testing.T) {
	for _, group := range CommandGroups(testApp(t), testManifest(t)) {
		for _, command := range group.Commands {
			switch command.Name {
			case "analyze", "fitness", "swaps", "deploy", "deployment", "telemetry", "signing", "validations", "logs", "build", "estimate-cost", "validate":
				t.Errorf("retired command %q still registered in %s", command.Name, group.Title)
			}
		}
	}
}
