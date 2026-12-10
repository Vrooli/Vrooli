package profile

import (
	"slices"

	"nutrition-planner/internal/eligibility"
)

var applianceFunctions = map[string][]string{
	"stove":           {"cooktop", "saute"},
	"oven":            {"oven"},
	"microwave":       {"microwave"},
	"air_fryer":       {"air_fry"},
	"rice_cooker":     {"rice_cook"},
	"pressure_cooker": {"pressure_cook"},
	"slow_cooker":     {"slow_cook"},
}

var defaultAppliances = []string{
	"stove", "oven", "microwave", "air_fryer", "rice_cooker", "pressure_cooker",
	"slow_cooker", "blender", "kettle", "food_processor", "immersion_blender",
	"refrigerator", "freezer",
}

// EligibilityProfile converts saved kitchen choices to planner evidence.
// An empty appliance selection means the kitchen has not been limited, so use
// the full appliance set. A non-empty selection is treated as intentional and
// only the matching capabilities are available.
func EligibilityProfile(p Profile) eligibility.Profile {
	appliances := slices.Clone(p.Appliances)
	functions := make([]string, 0)
	for _, device := range p.KitchenDevices {
		functions = append(functions, device.Capabilities...)
	}
	if len(appliances) == 0 {
		appliances = slices.Clone(defaultAppliances)
		functions = append(functions, "cooktop", "oven", "microwave", "air_fry", "rice_cook", "pressure_cook", "slow_cook", "saute")
	} else {
		for _, appliance := range appliances {
			functions = append(functions, applianceFunctions[appliance]...)
		}
	}

	return eligibility.Profile{
		Revision: p.Revision, ExcludedGroups: append(slices.Clone(p.ActiveRules), p.ExcludedGroups...),
		Allergies: slices.Clone(p.Allergies), Appliances: appliances, Cookware: slices.Clone(p.Cookware),
		Tools: slices.Clone(p.Tools), DeviceFunctions: unique(functions),
	}
}

func unique(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
