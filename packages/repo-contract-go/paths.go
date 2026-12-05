package repocontract

import (
	"path/filepath"
	"strings"
)

func ScenarioRoot(repoRoot, scenario string) string {
	repoRoot = filepath.Clean(repoRoot)
	scenarioDir := "scenarios"
	contract, contractErr := LoadDefault(repoRoot)
	if contractErr == nil && strings.TrimSpace(contract.doc.Layout.ScenarioDir) != "" {
		scenarioDir = contract.doc.Layout.ScenarioDir
	}
	scenario, identifierErr := cleanIdentifier(scenario)
	if identifierErr != nil {
		// This compatibility API cannot return validation errors. Keep invalid
		// identifiers inside the configured scenario directory; callers that
		// need an error should use Contract.ScenarioRoot.
		return filepath.Join(repoRoot, filepath.FromSlash(scenarioDir), "__invalid_scenario_id__")
	}
	if contractErr == nil {
		if resolved, err := contract.ScenarioRoot(repoRoot, scenario); err == nil {
			return resolved
		}
	}
	return filepath.Join(repoRoot, filepath.FromSlash(scenarioDir), scenario)
}

func ScenarioTemplateRoot(repoRoot string) string {
	repoRoot = filepath.Clean(repoRoot)
	if contract, err := LoadDefault(repoRoot); err == nil {
		if resolved, err := contract.TopLevelDir(repoRoot, "templates"); err == nil {
			return filepath.Join(resolved, "scenarios")
		}
	}
	return filepath.Join(repoRoot, "templates", "scenarios")
}

func ResourceTemplateRoot(repoRoot string) string {
	repoRoot = filepath.Clean(repoRoot)
	if contract, err := LoadDefault(repoRoot); err == nil {
		if resolved, err := contract.TopLevelDir(repoRoot, "templates"); err == nil {
			return filepath.Join(resolved, "resources")
		}
	}
	return filepath.Join(repoRoot, "templates", "resources")
}

func (c *Contract) ScenarioFile(repoRoot, scenario, key string) (string, error) {
	root, err := c.ScenarioRoot(repoRoot, scenario)
	if err != nil {
		return "", err
	}
	rel, ok := c.doc.Scenario.WellKnownPaths[strings.TrimSpace(key)]
	if !ok {
		return "", &Error{Kind: ErrNotFound, Message: "scenario well-known path not found", Details: key}
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

func (c *Contract) ResourceFile(repoRoot, resource, key string) (string, error) {
	root, err := c.ResourceRoot(repoRoot, resource)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(key) == "manifest" {
		return filepath.Join(root, filepath.FromSlash(c.doc.Resource.Manifest)), nil
	}
	rel, ok := c.doc.Resource.WellKnownPaths[strings.TrimSpace(key)]
	if !ok {
		return "", &Error{Kind: ErrNotFound, Message: "resource well-known path not found", Details: key}
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

func (c *Contract) TopLevelDir(repoRoot, key string) (string, error) {
	var rel string
	switch strings.TrimSpace(key) {
	case "project_config":
		rel = c.doc.Layout.ProjectConfigDir
	case "scenarios":
		rel = c.doc.Layout.ScenarioDir
	case "resources":
		rel = c.doc.Layout.ResourceDir
	case "templates":
		rel = c.doc.Layout.TemplateDir
	case "packages":
		rel = c.doc.Layout.PackageDir
	case "cmd":
		rel = c.doc.Layout.CommandDir
	case "internal":
		rel = c.doc.Layout.InternalDir
	case "docs":
		rel = c.doc.Layout.DocsDir
	default:
		return "", &Error{Kind: ErrNotFound, Message: "top-level dir not found", Details: key}
	}
	return filepath.Join(filepath.Clean(repoRoot), filepath.FromSlash(rel)), nil
}
