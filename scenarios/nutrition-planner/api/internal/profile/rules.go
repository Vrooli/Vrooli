package profile

import "strings"

const CurrentPresetVersion int64 = 1
const DefaultPreset = "everything"

var presetRules = map[string][]string{
	DefaultPreset: {}, "vegan": {"animal_products", "milk", "eggs", "meat", "fish", "shellfish"},
	"vegetarian": {"meat", "fish", "shellfish"}, "pescatarian": {"meat"},
	"plant-forward": {"red_meat"}, "my-own-way": {},
}

// CanonicalPreset names the rule set applied to a stored or requested preset.
func CanonicalPreset(preset string) string {
	preset = strings.ToLower(strings.TrimSpace(preset))
	if _, ok := presetRules[preset]; !ok {
		return DefaultPreset
	}
	return preset
}

func ExpandPreset(preset string) []string {
	return append([]string(nil), presetRules[CanonicalPreset(preset)]...)
}
