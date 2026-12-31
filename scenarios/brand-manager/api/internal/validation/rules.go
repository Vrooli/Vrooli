// Package validation projects the catalog answers into the shared Test Genie contract.
package validation

import (
	"errors"
	"fmt"
	"strings"

	"brand-manager/internal/catalog"
)

var (
	ErrPolicy      = errors.New("load branding settings")
	ErrInspection  = errors.New("inspect branding")
	ErrUnknownRule = catalog.ErrUnknownRule
)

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
	Skipped  map[string]string
}

func (s *ScanResult) AllSkipped() bool { return len(s.Skipped) == len(catalog.Questions()) }

func inspect(scenario, root string) (*catalog.App, error) {
	policy, err := catalog.LoadPolicy()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPolicy, err)
	}
	app, err := catalog.Inspect(scenario, root, policy)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInspection, err)
	}
	return app, nil
}

func ScanScenario(scenario, root string) (*ScanResult, error) {
	app, err := inspect(scenario, root)
	if err != nil {
		return nil, err
	}
	return findings(app)
}

func findings(app *catalog.App) (*ScanResult, error) {
	result := &ScanResult{Scenario: app.Scenario, Skipped: map[string]string{}}
	for _, q := range catalog.Questions() {
		answer, ok := app.Answers[q.ID]
		if !ok || strings.TrimSpace(answer.Text) == "" {
			return nil, fmt.Errorf("%w: missing answer for %s", ErrInspection, q.ID)
		}
		switch answer.Kind {
		case "":
			continue
		case "q":
			result.Skipped[q.ID] = answer.Text
		case "w", "b":
			result.Findings = append(result.Findings, finding(q, app, answer))
		default:
			return nil, fmt.Errorf("%w: unknown answer %q for %s", ErrInspection, answer.Kind, q.ID)
		}
	}
	return result, nil
}

func finding(q catalog.Question, app *catalog.App, answer catalog.Answer) Finding {
	severity := SeverityWarning
	if answer.Kind == "b" {
		severity = SeverityError
	}
	return Finding{
		RuleID: q.ID, Severity: severity, Title: q.Title, Description: answer.Text, FilePath: answer.FilePath,
		WhyItMatters: q.Why, RecommendedRemediation: q.Help,
		Evidence:         evidence(q.ID, app),
		AutofixAvailable: answer.Fixable,
	}
}

func BuildFixCandidates(scenario, root string, ids []string, apply bool, expected string) ([]catalog.Candidate, []string, error) {
	if err := catalog.ValidateRules(ids); err != nil {
		return nil, nil, err
	}
	app, err := inspect(scenario, root)
	if err != nil {
		return nil, nil, err
	}
	return app.Fix(root, ids, apply, expected)
}

// Include the observations needed to diagnose this question. Avoid duplicating
// a long list of unrelated target issues on every finding.
func evidence(id string, app *catalog.App) map[string]any {
	data := map[string]any{"external": app.External}
	switch id {
	case "name":
		data["name"], data["home"], data["title"] = app.Name, app.Home, app.Title
	case "icon":
		data["icon"], data["targetIssues"] = app.Kind, app.Issues
	case "tab":
		data["icon"] = app.Kind
	case "link":
		data["hasDescription"] = app.Description != ""
	case "ver":
		data["brand"], data["version"] = app.Brand, app.Version
	}
	return data
}
