package workspace

import "strings"

// Messages are returned to clients. Use fixed field names, never submitted values.
type invalidDocument string

func (e invalidDocument) Error() string { return string(e) }

// ValidateReviewFields checks the fields used to decide whether a write
// requires operator review. The editor and agent routes must accept the same
// representation or one bad save can make every later decision unreadable.
func ValidateReviewFields(b map[string]any) error {
	if number(b["ver"]) < 0 {
		return invalidDocument("Supply a nonnegative whole number for ver.")
	}
	if raw, exists := b["lock"]; exists {
		locks, ok := raw.(doc)
		if !ok {
			return invalidDocument("Supply lock as an object.")
		}
		for _, flag := range locks {
			if !isBool(flag) {
				return invalidDocument("Supply true or false for each field in lock.")
			}
		}
	}
	return nil
}

func validateBrand(id string, b doc) error {
	if b["id"] != id {
		return invalidDocument("Match the brand ID to the request path.")
	}
	name, _ := b["name"].(string)
	if strings.TrimSpace(name) == "" {
		return invalidDocument("Enter a brand name.")
	}
	if err := ValidateReviewFields(b); err != nil {
		return err
	}
	if fam := b["fam"]; fam != nil && !validFamilyKey(fam) {
		return invalidDocument("Choose a valid family name.")
	}
	if places := b["places"]; places != nil && !listOf(places, isObject) {
		return invalidDocument("Supply places as a list of destinations.")
	}
	if err := validateLogoModels(b); err != nil {
		return err
	}
	return normalize(b)
}

// Family names double as property keys in the editor.
func validFamilyKey(value any) bool {
	name, ok := value.(string)
	return ok && name != "__proto__" && name != "constructor" && name != "toString"
}

func validateLogoModels(b doc) error {
	for _, key := range []string{"m", "pub", "house"} {
		if b[key] == nil {
			continue
		}
		model, ok := b[key].(doc)
		if !ok {
			return invalidDocument("Supply " + key + " as a logo object.")
		}
		if layers := model["layers"]; layers != nil && !listOf(layers, isObject) {
			return invalidDocument("Supply " + key + ".layers as a list of layers.")
		}
	}
	return nil
}

// Fill editor defaults for command-line clients. Reject malformed collections
// before writing anything, since a broken document can prevent library startup.
func normalize(b doc) error {
	if err := normalizeCollections(b); err != nil {
		return err
	}
	if b["st"] == nil {
		b["st"] = "draft"
	}
	switch b["st"] {
	case "live", "approved", "review", "draft", "found", "none", "name":
	default:
		return invalidDocument("Choose a valid brand status.")
	}
	for key, defaults := range map[string]doc{
		"voice": {"say": "", "words": []any{}},
		"type":  {"h": "Ui", "b": "Ui"},
		"lock":  {},
		"wd":    {"lay": "side", "font": "Ui", "w": 640, "track": -2, "gap": .3, "up": false},
	} {
		if b[key] == nil {
			b[key] = defaults
			continue
		}
		shape, ok := b[key].(doc)
		if !ok {
			return invalidDocument("Supply " + key + " as an object.")
		}
		for k, v := range defaults {
			if shape[k] == nil {
				shape[k] = v
			}
		}
	}
	if !listOf(b["voice"].(doc)["words"], isString) {
		return invalidDocument("Supply voice.words as a list of words.")
	}
	return nil
}

func normalizeCollections(b doc) error {
	for _, key := range []string{"apps", "cols", "hist", "att"} {
		if b[key] == nil {
			b[key] = []any{}
		}
		entries, ok := b[key].([]any)
		if !ok {
			return invalidDocument("Supply " + key + " as a list.")
		}
		for _, entry := range entries {
			if key == "apps" {
				name, ok := entry.(string)
				if !ok || !validID.MatchString(name) {
					return invalidDocument("Use scenario identifiers in apps.")
				}
			} else if _, ok := entry.(doc); !ok {
				return invalidDocument("Supply objects in " + key + ".")
			}
		}
	}
	return nil
}

func listOf(v any, valid func(any) bool) bool {
	rows, ok := v.([]any)
	if !ok {
		return false
	}
	for _, item := range rows {
		if !valid(item) {
			return false
		}
	}
	return true
}

func isString(v any) bool { _, ok := v.(string); return ok }
func isObject(v any) bool { _, ok := v.(doc); return ok }
func isBool(v any) bool   { _, ok := v.(bool); return ok }
