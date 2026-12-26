package resources

import (
	"context"
	"path/filepath"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/operatorstate"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
)

func TestDiscoverReportUsesControllerOperatorStateSnapshot(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testscenario.WriteProjectResourceConfig(t, fixture.Root, "redis", true)
	testresource.WriteExternalCLIResourceFixture(t, fixture.Root, "redis", shelltest.BashShebang()+"exit 0\n")

	statePath := filepath.Join(fixture.Root, "operator", operatorstate.StateFile)
	testkitgo.WriteFile(t, statePath, `{"version":"1.0.0","resources":{"redis":{"enabled":false}}}`)
	controller := NewController(fixture.Root, filepath.Join(fixture.Root, "home"))
	controller.operatorState = operatorstate.New(operatorstate.Config{
		RepoRoot: fixture.Root,
		StatePath: func(context.Context) (string, error) {
			return statePath, nil
		},
	})

	report, err := controller.DiscoverReport()
	if err != nil {
		t.Fatalf("DiscoverReport: %v", err)
	}
	if len(report.Items) != 1 {
		t.Fatalf("resources = %#v, want one resource", report.Items)
	}
	if report.Items[0].Enabled {
		t.Fatalf("resource ignored controller operator state: %+v", report.Items[0])
	}
}
