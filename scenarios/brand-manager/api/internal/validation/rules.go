// Package validation projects the catalog answers into the shared Test Genie contract.
package validation

import "brand-manager/internal/catalog"

// Severity is the normalized severity string a finding carries.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Finding is a single branding rule result.
type Finding struct {
	RuleID                 string
	Severity               Severity
	Title                  string
	Description            string
	FilePath               string // scenario-relative, best effort
	WhyItMatters           string
	RecommendedRemediation string
	Evidence               map[string]any
	AutofixAvailable       bool
}

// ScanResult is the full outcome of a branding scan for one scenario.
type ScanResult struct {
	Scenario string
	Findings []Finding
}

var questions = []struct{ id, title, path, help string }{
	{"icon", "Does it have its own icon?", "ui/index.html", "Choose original artwork, approve it and deliver the icon set."},
	{"tab", "Can you find it in a browser tab?", "ui/index.html", "Provide a tab icon with a contrasting background or separate light and dark variants."},
	{"name", "Does it show its real name?", "ui/index.html", "Set service.displayName and align the phone name and page title."},
	{"link", "Does a shared link look right?", "ui/index.html", "Provide a social preview image and populate the Open Graph title and description."},
	{"ver", "Is it the approved version?", ".vrooli/brand.lock.json", "Review changed files and deliver the latest approved version."},
}

func ScanScenario(scenario, root string) (*ScanResult, error) {
	policy, err := catalog.LoadPolicy()
	if err != nil {
		return nil, err
	}
	app, err := catalog.Inspect(scenario, root, policy)
	if err != nil {
		return nil, err
	}
	return findings(app), nil
}
func findings(app *catalog.App) *ScanResult {
	result := &ScanResult{Scenario: app.Scenario}
	for _, q := range questions {
		answer := app.Answers[q.id]
		if answer.Kind != "w" && answer.Kind != "b" {
			continue
		}
		severity := SeverityWarning
		if answer.Kind == "b" {
			severity = SeverityError
		}
		result.Findings = append(result.Findings, Finding{
			RuleID: q.id, Severity: severity, Title: q.title, Description: answer.Text, FilePath: q.path,
			WhyItMatters: "The app should be recognisable and match its approved identity.", RecommendedRemediation: q.help,
			Evidence: map[string]any{"targetIssues": app.Issues, "external": app.External, "icon": app.Kind, "title": app.Title, "home": app.Home, "brand": app.Brand, "version": app.Version}, AutofixAvailable: answer.Fixable,
		})
	}
	return result
}

func BuildFixCandidates(scenario, root string, ids []string, apply bool) ([]catalog.Candidate, []string, error) {
	policy, err := catalog.LoadPolicy()
	if err != nil {
		return nil, nil, err
	}
	app, err := catalog.Inspect(scenario, root, policy)
	if err != nil {
		return nil, nil, err
	}
	return catalog.Fix(app, root, ids, apply)
}
