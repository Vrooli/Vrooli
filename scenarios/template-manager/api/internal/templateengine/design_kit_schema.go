package templateengine

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/santhosh-tekuri/jsonschema/v5"
	templatecontracts "github.com/vrooli/vrooli/scenarios/template-manager/api/internal/templatecontracts"
)

func validateDesignKitSchema(info templatecontracts.DesignKitInfo) []templatecontracts.DesignValidationIssue {
	kitPath := filepath.Join(info.Path, "kit.json")
	data, err := os.ReadFile(kitPath)
	if err != nil {
		return []templatecontracts.DesignValidationIssue{{Kit: info.ID, Path: "kit.json", Message: fmt.Sprintf("cannot read kit: %v", err)}}
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return []templatecontracts.DesignValidationIssue{{Kit: info.ID, Path: "kit.json", Message: fmt.Sprintf("invalid JSON: %v", err)}}
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(info.Path)))
	if err := validateJSONSchema(root, "design-kit.schema.json", value); err != nil {
		return []templatecontracts.DesignValidationIssue{{Kit: info.ID, Path: "kit.json", Message: fmt.Sprintf("schema validation failed: %v", err)}}
	}
	return nil
}

func validateJSONSchema(root, schemaName string, value any) error {
	schemaPath := filepath.Join(root, ".vrooli", "schemas", schemaName)
	schemaURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(schemaPath)}).String()
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	schema, err := compiler.Compile(schemaURL)
	if err != nil {
		return fmt.Errorf("cannot compile %s: %w", schemaName, err)
	}
	if err := schema.Validate(value); err != nil {
		return err
	}
	return nil
}
