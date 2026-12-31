package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/validation"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestRegisterLoadsProviderGroup(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(&cliapp.ScenarioApp{}, manifest)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	names := map[string]bool{}
	for _, sub := range group.Subcommands {
		names[sub.Name] = true
	}
	if group.Name != GroupName || len(group.Subcommands) != 3 || !names["validate"] || !names["fix"] || !names["fix-apply"] {
		t.Fatalf("unexpected group: %+v", group)
	}
}

func TestPresentationReportDoesNotSynthesizeHistoricalContract(t *testing.T) {
	summary, lines := presentationReport(&commonv1.PhasePresentation{ContractVersion: "legacy"})
	if summary == "" || len(lines) != 1 {
		t.Fatalf("historical presentation must be explicit: summary=%q lines=%v", summary, lines)
	}
}

func TestFindingsExplainWarningsWithoutOfferingManualRepairsAsAutomatic(t *testing.T) {
	rows, hints := findings(&validation.BrandingScanResponse{Scenario: "sample", Findings: []*validation.BrandingFinding{
		{RuleId: "icon", Description: "Starter artwork", RecommendedRemediation: "Choose a logo", Severity: "warning"},
		{RuleId: "name", Description: "Missing home name", AutofixAvailable: true},
	}})
	if len(rows) != 2 || !strings.Contains(rows[0], "Starter artwork") || !strings.Contains(rows[0], "Choose a logo") || len(hints) != 1 || hints[0] != "brand-manager provider fix sample --rule name" {
		t.Fatalf("rows %v, hints %v", rows, hints)
	}
}
