package hostreq

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func resolveSafeguardConfig(name string, manifest hostreqkit.SafeguardManifest, recorded map[string]any, required bool) (map[string]any, string, string) {
	if len(manifest.Config) == 0 {
		if len(recorded) == 0 {
			return nil, "", ""
		}
		return nil, fmt.Sprintf("invalid safeguard parameter(s) for %s: manifest declares no config schema", name), ""
	}

	config := make(map[string]any)
	if properties, ok := manifest.Config["properties"].(map[string]any); ok {
		for key, raw := range properties {
			property, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if value, exists := property["default"]; exists {
				config[key] = value
			}
		}
	}
	for key, value := range recorded {
		config[key] = value
	}
	if err := rejectUnknownOrSensitiveConfig(manifest.Config, config, ""); err != nil {
		return nil, fmt.Sprintf("invalid safeguard parameter(s) for %s: %v", name, err), ""
	}
	// Optional safeguards may be incomplete until an operator supplies required
	// values. Validate the composed defaults and recorded fields first, then
	// defer only the root required-field check. No apply handler receives this
	// value while ConfigUnconfigured is set.
	validationSchema := manifest.Config
	missing := missingRequiredConfig(manifest.Config, config)
	if len(missing) > 0 && !required {
		validationSchema = cloneSchemaMap(manifest.Config)
		delete(validationSchema, "required")
	}
	schemaData, err := json.Marshal(validationSchema)
	if err != nil {
		return nil, fmt.Sprintf("invalid safeguard parameter(s) for %s: cannot encode config schema: %v", name, err), ""
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("safeguard-config.json", bytes.NewReader(schemaData)); err != nil {
		return nil, fmt.Sprintf("invalid safeguard parameter(s) for %s: cannot compile config schema: %v", name, err), ""
	}
	schema, err := compiler.Compile("safeguard-config.json")
	if err != nil {
		return nil, fmt.Sprintf("invalid safeguard parameter(s) for %s: cannot compile config schema: %v", name, err), ""
	}
	if err := schema.Validate(config); err != nil {
		return nil, fmt.Sprintf("invalid safeguard parameter(s) for %s: %v", name, err), ""
	}
	if len(missing) > 0 && !required {
		return config, "", fmt.Sprintf("optional safeguard is unconfigured; set %s with `vrooli-onboarding operator set-safeguard-config --name %s --key <name> --value-json <json>`", strings.Join(missing, ", "), name)
	}
	return config, "", ""
}

func missingRequiredConfig(schema map[string]any, values map[string]any) []string {
	raw, ok := schema["required"].([]any)
	if !ok {
		return nil
	}
	missing := make([]string, 0, len(raw))
	for _, value := range raw {
		key, ok := value.(string)
		if ok && key != "" {
			if _, exists := values[key]; !exists {
				missing = append(missing, key)
			}
		}
	}
	slices.Sort(missing)
	return missing
}

func cloneSchemaMap(value map[string]any) map[string]any {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var clone map[string]any
	if err := json.Unmarshal(encoded, &clone); err != nil {
		return nil
	}
	return clone
}

// rejectUnknownOrSensitiveConfig checks the composed owner configuration
// against the manifest's declared object shape before runtime handlers run.
// A schema's additionalProperties schema is an explicit dynamic-field
// contract; absent/false additionalProperties rejects undeclared keys.
func rejectUnknownOrSensitiveConfig(schema any, value any, path string) error {
	node, _ := schema.(map[string]any)
	if node == nil || value == nil {
		return nil
	}
	if truthy(node["secret"]) || truthy(node["sensitive"]) || truthy(node["writeOnly"]) || sensitiveConfigName(path) {
		return fmt.Errorf("sensitive configuration field %s is unsupported", configPath(path))
	}
	if object, ok := value.(map[string]any); ok {
		properties, _ := node["properties"].(map[string]any)
		additional := node["additionalProperties"]
		for key, child := range object {
			childSchema, declared := properties[key]
			if !declared {
				switch extra := additional.(type) {
				case map[string]any:
					childSchema, declared = extra, true
				case bool:
					declared = extra
				}
			}
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			if !declared {
				return fmt.Errorf("unknown configuration field %s", childPath)
			}
			if err := rejectUnknownOrSensitiveConfig(childSchema, child, childPath); err != nil {
				return err
			}
		}
	}
	if array, ok := value.([]any); ok {
		itemSchema := node["items"]
		for index, child := range array {
			if err := rejectUnknownOrSensitiveConfig(itemSchema, child, fmt.Sprintf("%s[%d]", path, index)); err != nil {
				return err
			}
		}
	}
	return nil
}

func sensitiveConfigName(path string) bool {
	name := strings.ToLower(strings.TrimSpace(path))
	if bracket := strings.IndexByte(name, '['); bracket >= 0 {
		name = name[:bracket]
	}
	for _, marker := range []string{"secret", "token", "password", "passphrase", "credential", "privatekey", "private_key", "apikey", "api_key", "accesskey", "access_key"} {
		if name == marker || strings.HasSuffix(name, marker) || strings.HasPrefix(name, marker+"_") || strings.HasPrefix(name, marker+"-") || strings.Contains(name, "_"+marker+"_") || strings.Contains(name, "-"+marker+"-") || strings.Contains(name, "."+marker+".") {
			return true
		}
	}
	return false
}

func configPath(path string) string {
	if path == "" {
		return "<root>"
	}
	return path
}

func truthy(value any) bool { enabled, _ := value.(bool); return enabled }

func configDiffersFromDefaults(manifest hostreqkit.SafeguardManifest, recorded map[string]any) bool {
	if len(recorded) == 0 {
		return false
	}
	properties, _ := manifest.Config["properties"].(map[string]any)
	for key, value := range recorded {
		property, _ := properties[key].(map[string]any)
		defaultValue, hasDefault := property["default"]
		if !hasDefault || !reflect.DeepEqual(defaultValue, value) {
			return true
		}
	}
	return false
}

// ValidateSafeguardConfig validates an operator-provided config through the
// same manifest-backed resolver used by host requirement resolution. It is a
// write-boundary helper for scenario APIs that persist operator state without
// duplicating JSON-Schema handling.
func ValidateSafeguardConfig(name string, recorded map[string]any) error {
	catalog, err := loadRequirementCatalog()
	if err != nil {
		return err
	}
	manifest, ok := catalog.safeguards[name]
	if !ok {
		return fmt.Errorf("unknown safeguard %q", name)
	}
	if len(manifest.Config) == 0 {
		if len(recorded) == 0 {
			return nil
		}
		return fmt.Errorf("invalid safeguard parameter(s) for %s: manifest declares no config schema", name)
	}
	if err := rejectUnknownOrSensitiveConfig(manifest.Config, recorded, ""); err != nil {
		return fmt.Errorf("invalid safeguard parameter(s) for %s: %w", name, err)
	}
	// This is a partial-field write boundary. Root required fields may be set
	// across multiple CAS writes; full required-field validation happens after
	// defaults and persisted values are assembled in resolveSafeguardConfig.
	schema := cloneSchemaMap(manifest.Config)
	delete(schema, "required")
	schemaData, err := json.Marshal(schema)
	if err != nil {
		return fmt.Errorf("invalid safeguard parameter(s) for %s: cannot encode config schema: %w", name, err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("safeguard-config.json", bytes.NewReader(schemaData)); err != nil {
		return fmt.Errorf("invalid safeguard parameter(s) for %s: cannot compile config schema: %w", name, err)
	}
	compiled, err := compiler.Compile("safeguard-config.json")
	if err != nil {
		return fmt.Errorf("invalid safeguard parameter(s) for %s: cannot compile config schema: %w", name, err)
	}
	if err := compiled.Validate(recorded); err != nil {
		return fmt.Errorf("invalid safeguard parameter(s) for %s: %w", name, err)
	}
	return nil
}
