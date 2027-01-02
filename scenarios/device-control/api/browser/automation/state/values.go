package state

import (
	"encoding/json"
	"strings"
)

// IntValue safely extracts an integer from params, supporting int, int64, float64, float32, and string types.
func IntValue(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	v, ok := m[key]
	if !ok {
		return 0
	}

	switch t := v.(type) {
	case int:
		return t
	case int8:
		return int(t)
	case int16:
		return int(t)
	case int32:
		return int(t)
	case int64:
		return int(t)
	case uint:
		return int(t)
	case uint8:
		return int(t)
	case uint16:
		return int(t)
	case uint32:
		return int(t)
	case uint64:
		return int(t)
	case float32:
		return int(t)
	case float64:
		return int(t)
	case string:
		// Support string-encoded numbers (e.g., "1000" from form data)
		if i, err := parseInt(t); err == nil {
			return i
		}
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i)
		}
	}
	return 0
}

// NormalizeVariableValue normalizes a variable value based on its declared type.
func NormalizeVariableValue(value any, valueType string) any {
	switch strings.ToLower(strings.TrimSpace(valueType)) {
	case "boolean", "bool":
		if b, ok := parseBoolValue(value); ok {
			return b
		}
	case "number", "float", "int":
		if f, ok := ToFloat(value); ok {
			if strings.Contains(strings.ToLower(valueType), "int") {
				return int(f)
			}
			return f
		}
	case "json":
		if s, ok := value.(string); ok {
			var decoded any
			if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &decoded); err == nil {
				return decoded
			}
		}
	}
	return value
}

func parseBoolValue(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		return parseBool(v)
	}
	return false, false
}

// Simple parsing helpers to avoid importing strconv in multiple places
func parseInt(s string) (int, error) {
	var i int
	err := json.Unmarshal([]byte(s), &i)
	if err != nil {
		// Try float then truncate
		var f float64
		if err := json.Unmarshal([]byte(s), &f); err == nil {
			return int(f), nil
		}
	}
	return i, err
}

func parseBool(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes":
		return true, true
	case "false", "0", "no":
		return false, true
	}
	return false, false
}
