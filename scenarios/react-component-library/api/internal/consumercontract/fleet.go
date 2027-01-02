package consumercontract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type FleetFinding struct {
	Scenario string `json:"scenario"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type FleetReport struct {
	Scenarios int            `json:"scenarios"`
	Findings  int            `json:"findings"`
	ByRule    map[string]int `json:"byRule"`
	Results   []FleetFinding `json:"results"`
}

type ruleCheck struct {
	id    string
	check func(CheckContext) RuleResult
}

var adoptionRules = []ruleCheck{
	{"standard_component_adoption_contracts", checkComponentAdoptionContracts},
	{"standard_component_canon_unengaged", checkComponentCanonUnengaged},
	{"standard_component_kit_affinity", checkComponentKitAffinity},
	{"standard_component_location", checkComponentLocation},
	{"standard_component_version_staleness", checkComponentVersionStaleness},
	{"standard_raw_primitive_overuse", checkRawPrimitiveOveruse},
	{"standard_unused_custom_component", checkUnusedCustomComponent},
	{"standard_design_token_bypass", checkDesignTokenBypass},
	{"standard_no_raw_hex", checkNoRawHex},
}

func ScanFleet(repoRoot string) (FleetReport, error) {
	scenariosRoot := filepath.Join(repoRoot, "scenarios")
	entries, err := os.ReadDir(scenariosRoot)
	if err != nil {
		return FleetReport{}, err
	}
	report := FleetReport{ByRule: map[string]int{}, Results: []FleetFinding{}}
	for _, rule := range adoptionRules {
		report.ByRule[rule.id] = 0
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		uiRoot := filepath.Join(scenariosRoot, entry.Name(), "ui")
		if _, err := os.Stat(filepath.Join(uiRoot, "src")); err != nil {
			continue
		}
		packageBytes, err := os.ReadFile(filepath.Join(uiRoot, "package.json"))
		if err != nil {
			continue
		}
		var pkg struct {
			Dependencies     map[string]string `json:"dependencies"`
			DevDependencies  map[string]string `json:"devDependencies"`
			PeerDependencies map[string]string `json:"peerDependencies"`
		}
		if json.Unmarshal(packageBytes, &pkg) != nil {
			continue
		}
		deps := map[string]string{}
		for key, value := range pkg.Dependencies {
			deps[key] = value
		}
		for key, value := range pkg.DevDependencies {
			deps[key] = value
		}
		for key, value := range pkg.PeerDependencies {
			deps[key] = value
		}
		if deps["react"] == "" || deps["react-dom"] == "" {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		root := filepath.Join(scenariosRoot, name)
		ctx := CheckContext{ScenarioRoot: root, ScenarioName: name, Sources: walkSources(root, "ui/src"), TestSources: walkSourceKind(root, "ui", true)}
		for _, rule := range adoptionRules {
			result := rule.check(ctx)
			for _, violation := range result.Violations {
				report.ByRule[rule.id]++
				report.Results = append(report.Results, FleetFinding{Scenario: name, File: violation.FilePath, Line: violation.Line, Code: rule.id, Message: violation.Title + ": " + violation.Description})
			}
		}
	}
	report.Scenarios = len(names)
	report.Findings = len(report.Results)
	return report, nil
}

func (report FleetReport) ErrorSummary() string {
	return fmt.Sprintf("%d scenarios, %d adoption findings", report.Scenarios, report.Findings)
}
