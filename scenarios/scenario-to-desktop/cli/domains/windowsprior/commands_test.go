package windowsprior

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"scenario-to-desktop/cli/internal/support"
	internal "scenario-to-desktop/cli/internal/windowsprior"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestCommandRegistration(t *testing.T) {
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "scenario-to-desktop-test", Version: "test"})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp() error: %v", err)
	}
	deps := support.Dependencies{Core: func() *cliapp.ScenarioApp { return app }}
	commands := New(deps)
	if commands.host == nil || commands.now == nil {
		t.Fatal("New() returned an incomplete command owner")
	}
	group := Register(deps)
	if group.Name != "windows-prior" || len(group.Subcommands) != 1 || group.Subcommands[0].Name != "check" {
		t.Fatalf("unexpected group: %#v", group)
	}
	cliapptest.AssertPrimitiveEvidence(t, group.Subcommands[0], cliapp.PrimitiveAction)
	if len(group.Subcommands[0].Args.Flags) != 5 {
		t.Fatalf("check flags = %d, want 5", len(group.Subcommands[0].Args.Flags))
	}
}

func TestCheckPrimitiveRendersRefusalWithoutMutation(t *testing.T) {
	commands := &Commands{host: internal.DefaultHost(), now: func() time.Time {
		return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	}}
	args := []string{
		"--inventory", `C:\Transfer\Prior.json`,
		"--inventory-digest", "sha256:" + strings.Repeat("a", 64),
		"--installer", `C:\Transfer\setup.exe`,
		"--installer-digest", "sha256:" + strings.Repeat("b", 64),
		"--root", `C:\Program Files\Example App`,
	}
	modes := cliapptest.RunPrimitiveHandlerModes(t, commands.checkPrimitive(), checkSchema(), args, nil)
	if modes.HumanErr == nil || modes.JSONErr == nil {
		t.Fatalf("unsupported host should refuse in both modes: human=%v json=%v", modes.HumanErr, modes.JSONErr)
	}
	if !strings.Contains(modes.Human, "refused") || !strings.Contains(modes.Human, "unsupported_host") {
		t.Fatalf("human report missing refusal reason: %s", modes.Human)
	}
	var outcome internal.Outcome
	if err := json.Unmarshal([]byte(modes.JSON), &outcome); err != nil {
		t.Fatalf("JSON report is invalid: %v\n%s", err, modes.JSON)
	}
	if outcome.Status != "refused" || outcome.Mutation || outcome.ProofAuthority || outcome.CleanInstallProof || outcome.InPlaceUpdate {
		t.Fatalf("unexpected JSON outcome: %+v", outcome)
	}
	if len(outcome.Reasons) == 0 || outcome.Reasons[0] != "unsupported_host" {
		t.Fatalf("unexpected reasons: %v", outcome.Reasons)
	}
}
