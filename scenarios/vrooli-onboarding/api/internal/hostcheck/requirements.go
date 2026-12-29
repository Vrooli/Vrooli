package hostcheck

import (
	"context"
	"fmt"
	"sort"
	"strings"

	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

func schemaContainsSecret(name string, schema any) bool {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "secret") || strings.Contains(lower, "token") || strings.Contains(lower, "password") || strings.Contains(lower, "credential") {
		return true
	}
	switch node := schema.(type) {
	case map[string]any:
		if node["secret"] == true || node["sensitive"] == true || strings.EqualFold(fmt.Sprint(node["format"]), "password") {
			return true
		}
		if properties, ok := node["properties"].(map[string]any); ok {
			for childName, child := range properties {
				if schemaContainsSecret(childName, child) {
					return true
				}
			}
		}
		if items, ok := node["items"]; ok && schemaContainsSecret("", items) {
			return true
		}
		if additional, ok := node["additionalProperties"]; ok {
			if child, isSchema := additional.(map[string]any); isSchema && schemaContainsSecret("", child) {
				return true
			}
		}
	case []any:
		for _, child := range node {
			if schemaContainsSecret("", child) {
				return true
			}
		}
	}
	return false
}

func redactHostConfig(config, schema map[string]any) map[string]any {
	result := make(map[string]any, len(config))
	for key, value := range config {
		result[key] = value
	}
	for _, key := range SecretFields(schema) {
		delete(result, key)
	}
	return result
}

func List(ctx context.Context, _ string) ([]hostdomain.Requirement, []hostdomain.Requirement, error) {
	root, err := installation.Catalog()
	if err != nil {
		return nil, nil, err
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	models, err := installation.AppsFor(root, state)
	if err != nil {
		return nil, nil, err
	}
	closure, err := installation.ClosureOf(root, models, state)
	if err != nil {
		return nil, nil, err
	}
	response, err := For(root, state, closure)
	if err != nil {
		return nil, nil, err
	}
	tools, safeguards, err := hostRequirementsToDomain(root, response)
	return tools, safeguards, err
}

func hostRequirementsToDomain(root string, response Requirements) ([]hostdomain.Requirement, []hostdomain.Requirement, error) {
	convert := func(kind string, items []Item) []hostdomain.Requirement {
		result := make([]hostdomain.Requirement, 0, len(items))
		for _, item := range items {
			observed := InspectTool(item)
			if kind == "safeguard" {
				observed = InspectSafeguard(root, item)
			}
			result = append(result, hostdomain.Requirement{
				Name: item.Name, Required: item.Required, Reason: item.Reason, Notes: item.Notes,
				Description: item.Description, PlainName: item.Plain.Name, PlainLine: item.Plain.Line, Risk: item.Risk, Privilege: item.Privilege, Bundling: item.Bundling,
				Platforms: item.Platforms, Commands: item.Commands, ConfigSchema: item.ConfigSchema, Config: redactHostConfig(item.Config, item.ConfigSchema),
				Status: item.Status, Disposition: hostDisposition(observed.Status, observed.Detail), Detail: observed.Detail,
				Remediation: observed.Remediation,
			})
		}
		return result
	}
	return convert("tool", response.Tools), convert("safeguard", response.Safeguards), nil
}

func hostDisposition(status, detail string) string {
	lower := strings.ToLower(detail)
	if strings.Contains(lower, "permission denied") || strings.Contains(lower, "operation not permitted") {
		return "permission_denied"
	}
	if strings.Contains(lower, "content mismatch") || strings.Contains(lower, "does not match") || strings.Contains(lower, "differs") {
		return "content_mismatch"
	}
	switch status {
	case "ready":
		return "ready"
	case "missing":
		return "missing"
	case "deferred":
		return "deferred"
	case NotKnown:
		return NotKnown
	case "unsupported":
		return "unsupported"
	case "not_applicable":
		return "not_applicable"
	default:
		return ""
	}
}

func ConfigFields(schema map[string]any) []string {
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil
	}
	fields := make([]string, 0, len(properties))
	for name := range properties {
		fields = append(fields, name)
	}
	sort.Strings(fields)
	return fields
}

func SecretFields(schema map[string]any) []string {
	secretFields := make([]string, 0)
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return secretFields
	}
	for name, raw := range properties {
		if schemaContainsSecret(name, raw) {
			secretFields = append(secretFields, name)
		}
	}
	sort.Strings(secretFields)
	return secretFields
}
