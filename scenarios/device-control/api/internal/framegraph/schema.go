package framegraph

import (
	"fmt"
	"strconv"
	"strings"
)

// ValidateFieldInfo checks that a component field declaration is coherent.
// It validates metadata shape only; it is not used to reject runtime config.
func ValidateFieldInfo(field FieldInfo, requireName bool) error {
	if requireName && strings.TrimSpace(field.Name) == "" {
		return fmt.Errorf("field requires a name")
	}
	if strings.TrimSpace(field.Description) == "" {
		return fmt.Errorf("field %q requires a description", field.Name)
	}
	switch field.Type {
	case FieldString, FieldJSON:
	case FieldInteger:
		if field.Default != "" {
			if _, err := strconv.Atoi(field.Default); err != nil {
				return fmt.Errorf("field %q integer default %q is invalid", field.Name, field.Default)
			}
		}
	case FieldNumber:
		if field.Default != "" {
			if _, err := strconv.ParseFloat(field.Default, 64); err != nil {
				return fmt.Errorf("field %q number default %q is invalid", field.Name, field.Default)
			}
		}
	case FieldBoolean:
		if field.Default != "" && field.Default != "true" && field.Default != "false" {
			return fmt.Errorf("field %q boolean default %q is invalid", field.Name, field.Default)
		}
	case FieldEnum:
		if len(field.Values) == 0 {
			return fmt.Errorf("field %q enum requires values", field.Name)
		}
		if field.Default != "" {
			matched := false
			for _, value := range field.Values {
				if value == field.Default {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("field %q enum default %q is not in values", field.Name, field.Default)
			}
		}
	case FieldObject:
		if len(field.Fields) == 0 {
			return fmt.Errorf("field %q object requires fields", field.Name)
		}
		seen := map[string]bool{}
		for _, child := range field.Fields {
			if seen[child.Name] {
				return fmt.Errorf("field %q repeats property %q", field.Name, child.Name)
			}
			seen[child.Name] = true
			if err := ValidateFieldInfo(child, true); err != nil {
				return err
			}
		}
	case FieldArray, FieldMap:
		if field.Item == nil {
			return fmt.Errorf("field %q %s requires an item schema", field.Name, field.Type)
		}
		if err := ValidateFieldInfo(*field.Item, false); err != nil {
			return err
		}
	default:
		return fmt.Errorf("field %q declares unsupported type %q", field.Name, field.Type)
	}
	return nil
}
