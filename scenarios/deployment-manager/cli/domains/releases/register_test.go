package releases

import (
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

func TestRegister(t *testing.T) {
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(app, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if group.Name != "releases" || !group.NeedsAPI || len(group.OrphanBindings) != 0 {
		t.Fatal(group.Name, group.OrphanBindings)
	}
	names := map[string]bool{}
	for _, cmd := range group.Subcommands {
		if names[cmd.Name] || (cmd.Run == nil && cmd.RunCtx == nil) {
			t.Fatal(cmd.Name)
		}
		names[cmd.Name] = true
	}
	for _, name := range []string{"list", "get", "operation", "dossier", "health", "start", "verify", "reconcile", "register-candidate", "register-destination", "recover", "operations", "qualify", "qualification", "wait-qualification", "resume-cloud", "check-staging-order", "resume-cloud-verification", "observe-cloud-health", "reconcile-cloud-recovery", "request-cloud-lease-renewal", "close-unapproved-cloud-release", "request-cloud-teardown"} {
		if !names[name] {
			t.Fatal(name)
		}
	}
}
