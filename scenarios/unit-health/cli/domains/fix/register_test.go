package fix

import (
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

func TestRegisterLoadsPreviewAndApplyCommandsFromManifest(t *testing.T) {
	manifest, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}

	group, err := Register(&cliapp.ScenarioApp{}, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if group.Name != GroupName {
		t.Fatalf("group name = %q, want %q", group.Name, GroupName)
	}
	if len(group.Subcommands) != 2 {
		t.Fatalf("fix commands = %+v, want preview and apply", group.Subcommands)
	}
	for _, command := range group.Subcommands {
		if command.RunCtx == nil {
			t.Errorf("%s command has no context handler", command.Name)
		}
		if command.Name != "preview" && command.Name != "apply" {
			t.Errorf("unexpected fix command %q", command.Name)
		}
	}
}
