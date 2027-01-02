package templateengine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	templatecontracts "github.com/vrooli/vrooli/scenarios/template-manager/api/internal/templatecontracts"
)

type designVocabulary struct {
	IDs     []string `json:"ids"`
	Classes []struct {
		ID          string `json:"id"`
		Tier        string `json:"tier"`
		Description string `json:"description"`
	} `json:"classes"`
	Skills []struct {
		Path    string   `json:"path"`
		Classes []string `json:"classes"`
	} `json:"skills"`
	Archetypes []struct {
		ID string `json:"id"`
	} `json:"archetypes"`
}

type designKitVocabularyFields struct {
	Feel  []string `json:"feel"`
	Avoid []string `json:"avoid"`
}

type designTargetVocabularies struct {
	Intent struct {
		Feel  []string `json:"feel"`
		Avoid []string `json:"avoid"`
	} `json:"intent"`
	Surfaces []struct {
		Archetype string `json:"archetype"`
	} `json:"surfaces"`
	Change struct {
		Overrides []struct {
			Class string `json:"class"`
		} `json:"overrides"`
	} `json:"change"`
}

func loadDesignVocabularies(root string) (map[string]map[string]struct{}, []templatecontracts.DesignValidationIssue) {
	registries := map[string]struct {
		file  string
		field string
	}{
		"feel":           {"feel.json", "ids"},
		"avoid":          {"avoid.json", "ids"},
		"change-classes": {"change-classes.json", "classes"},
		"archetypes":     {"archetypes.json", "archetypes"},
	}
	schemas := map[string]string{
		"feel":           "design-vocabulary-ids.schema.json",
		"avoid":          "design-vocabulary-ids.schema.json",
		"change-classes": "design-change-classes.schema.json",
		"archetypes":     "design-archetypes.schema.json",
	}
	known := make(map[string]map[string]struct{}, len(registries))
	var issues []templatecontracts.DesignValidationIssue
	for name, registry := range registries {
		path := filepath.Join("templates", "design", registry.file)
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: "cannot load closed vocabulary; restore this registry before validating designs"})
			continue
		}
		var value designVocabulary
		if err := json.Unmarshal(data, &value); err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("invalid JSON: %v", err)})
			continue
		}
		var document any
		if err := json.Unmarshal(data, &document); err != nil {
			continue
		}
		if err := validateJSONSchema(root, schemas[name], document); err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("schema validation failed: %v", err)})
		}
		ids := value.IDs
		if registry.field == "classes" {
			for _, entry := range value.Classes {
				ids = append(ids, entry.ID)
			}
		} else if registry.field == "archetypes" {
			for _, entry := range value.Archetypes {
				ids = append(ids, entry.ID)
			}
		}
		if len(ids) == 0 {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("registry must define at least one %s id", name)})
			continue
		}
		known[name] = make(map[string]struct{}, len(ids))
		for _, id := range ids {
			if id == "" || strings.TrimSpace(id) != id {
				issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("registry contains an empty or padded %s id", name)})
				continue
			}
			if _, duplicate := known[name][id]; duplicate {
				issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("duplicate %s id %q", name, id)})
				continue
			}
			known[name][id] = struct{}{}
		}
		if name == "change-classes" {
			issues = append(issues, validateChangeClassSkills(root, path, value)...)
		}
	}
	return known, issues
}

func validateChangeClassSkills(root, registryPath string, registry designVocabulary) []templatecontracts.DesignValidationIssue {
	known := make(map[string]struct{}, len(registry.Classes))
	for _, class := range registry.Classes {
		known[class.ID] = struct{}{}
	}
	covered := make(map[string]struct{}, len(registry.Classes))
	var issues []templatecontracts.DesignValidationIssue
	for _, skill := range registry.Skills {
		cleanPath, ok := cleanRelativePath(skill.Path)
		if !ok || !strings.HasPrefix(filepath.ToSlash(cleanPath), "scenarios/") {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: registryPath, Message: fmt.Sprintf("skill reference %q must be a repository-relative scenario skill path", skill.Path)})
			continue
		}
		if stat, err := os.Stat(filepath.Join(root, cleanPath)); err != nil || stat.IsDir() {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: registryPath, Message: fmt.Sprintf("skill reference %q does not resolve to a file", skill.Path)})
		}
		for _, id := range skill.Classes {
			if _, exists := known[id]; !exists {
				issues = append(issues, templatecontracts.DesignValidationIssue{Path: registryPath, Message: fmt.Sprintf("skill reference %q names unknown class %q", skill.Path, id)})
				continue
			}
			covered[id] = struct{}{}
		}
	}
	for id := range known {
		if _, exists := covered[id]; !exists {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: registryPath, Message: fmt.Sprintf("class %q has no skill reference", id)})
		}
	}
	return issues
}

func validateDesignTargets(root string, vocabularies map[string]map[string]struct{}) []templatecontracts.DesignValidationIssue {
	pattern := filepath.Join(root, "scenarios", "*", "experience", "design.json")
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return []templatecontracts.DesignValidationIssue{{Path: "scenarios/*/experience/design.json", Message: fmt.Sprintf("cannot find design targets: %v", err)}}
	}
	var issues []templatecontracts.DesignValidationIssue
	for _, fullPath := range paths {
		relative, err := filepath.Rel(root, fullPath)
		if err != nil {
			relative = fullPath
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: filepath.ToSlash(relative), Message: fmt.Sprintf("cannot read design target: %v", err)})
			continue
		}
		var target designTargetVocabularies
		if err := json.Unmarshal(data, &target); err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: filepath.ToSlash(relative), Message: fmt.Sprintf("invalid JSON: %v", err)})
			continue
		}
		path := filepath.ToSlash(relative)
		issues = append(issues, validateVocabularyValues("", path, "intent.feel", target.Intent.Feel, vocabularies["feel"])...)
		issues = append(issues, validateVocabularyValues("", path, "intent.avoid", target.Intent.Avoid, vocabularies["avoid"])...)
		for index, surface := range target.Surfaces {
			if surface.Archetype != "" {
				issues = append(issues, validateVocabularyValue("", path, fmt.Sprintf("surfaces[%d].archetype", index), surface.Archetype, vocabularies["archetypes"])...)
			}
		}
		for index, override := range target.Change.Overrides {
			if override.Class != "" {
				issues = append(issues, validateVocabularyValue("", path, fmt.Sprintf("change.overrides[%d].class", index), override.Class, vocabularies["change-classes"])...)
			}
		}
	}
	return issues
}

func validateVocabularyValues(kit, path, field string, values []string, known map[string]struct{}) []templatecontracts.DesignValidationIssue {
	var issues []templatecontracts.DesignValidationIssue
	for index, value := range values {
		issues = append(issues, validateVocabularyValue(kit, path, fmt.Sprintf("%s[%d]", field, index), value, known)...)
	}
	return issues
}

func validateDesignKitVocabularies(kit templatecontracts.DesignKitInfo, vocabularies map[string]map[string]struct{}) []templatecontracts.DesignValidationIssue {
	fields := designKitVocabularyFields{Feel: kit.Manifest.Feel, Avoid: kit.Manifest.Avoid}
	path := "kit.json"
	data, err := os.ReadFile(filepath.Join(kit.Path, "kit.json"))
	if err == nil {
		path = "kit.json"
		if err := json.Unmarshal(data, &fields); err != nil {
			return []templatecontracts.DesignValidationIssue{{Kit: kit.ID, Path: path, Message: fmt.Sprintf("invalid JSON: %v", err)}}
		}
	} else if !os.IsNotExist(err) {
		return []templatecontracts.DesignValidationIssue{{Kit: kit.ID, Path: "kit.json", Message: fmt.Sprintf("cannot read kit vocabulary fields: %v", err)}}
	}
	issues := validateVocabularyValues(kit.ID, path, "feel", fields.Feel, vocabularies["feel"])
	return append(issues, validateVocabularyValues(kit.ID, path, "avoid", fields.Avoid, vocabularies["avoid"])...)
}

func validateVocabularyValue(kit, path, field, value string, known map[string]struct{}) []templatecontracts.DesignValidationIssue {
	if _, exists := known[value]; exists {
		return nil
	}
	allowed := make([]string, 0, len(known))
	for id := range known {
		allowed = append(allowed, id)
	}
	sort.Strings(allowed)
	return []templatecontracts.DesignValidationIssue{{
		Kit: kit, Path: path,
		Message: fmt.Sprintf("%s uses unknown id %q; choose a registered id: %s", field, value, strings.Join(allowed, ", ")),
	}}
}
