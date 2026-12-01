package portability

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/recipe"
)

const LegacyFormat = "legacy.prototype"

// LegacyImport carries draft recipes and the evidence limits the user reviews.
type LegacyImport struct {
	Recipes     []Recipe
	Assertions  []LegacyRecipeAssertions
	Warnings    []string
	Template    *LegacyWeekTemplate
	Provenance  string
	Fingerprint string
}

type LegacyRecipeAssertions struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Reviewed *bool  `json:"reviewed"`
	Sample   bool   `json:"sample"`
	Servings string `json:"servings"`
	Calories string `json:"caloriesPerServing"`
	Protein  string `json:"proteinPerServing"`
	Cost     string `json:"costPerServingUnknownCurrency"`
	Minutes  string `json:"effortMinutesUnknownBasis"`
}

// LegacyWeekTemplate retains positions from the prototype's seven-day UI.
// Nil choices remain open positions. History is never applied to live ledgers.
type LegacyWeekTemplate struct {
	Format      string            `json:"format"`
	Profile     LegacyProfile     `json:"profile"`
	Plan        []*string         `json:"plan"`
	RecipeNames map[string]string `json:"recipeNames"`
	Completed   []int             `json:"completed"`
	Checked     []string          `json:"checked"`
}

type LegacyProfile struct {
	Diet            string            `json:"diet"`
	SuggestedPreset string            `json:"suggestedPreset,omitempty"`
	CustomName      string            `json:"customName"`
	ExcludedGroups  []string          `json:"excludedGroups"`
	Allergens       []string          `json:"allergens"`
	Avoid           []string          `json:"avoid"`
	Appliances      []string          `json:"appliances"`
	Priorities      map[string]string `json:"priorities,omitempty"`
	SetupComplete   bool              `json:"setupComplete"`
}

type legacyRecipe struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Subtitle   string          `json:"subtitle"`
	Flavor     string          `json:"flavor"`
	Notes      string          `json:"notes"`
	Source     string          `json:"source"`
	Reviewed   *bool           `json:"reviewed"`
	Sample     bool            `json:"sample"`
	Servings   json.RawMessage `json:"servings"`
	Items      []legacyItem    `json:"items"`
	Steps      []legacyStep    `json:"steps"`
	Groups     []string        `json:"groups"`
	Allergens  []string        `json:"allergens"`
	Appliances []string        `json:"appliances"`
	Calories   json.RawMessage `json:"calories"`
	Protein    json.RawMessage `json:"protein"`
	Cost       json.RawMessage `json:"cost"`
	Minutes    json.RawMessage `json:"minutes"`
}

type legacyItem struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Unit     string          `json:"unit"`
	StockKey string          `json:"stockKey,omitempty"`
	Quantity json.RawMessage `json:"quantity"`
}

type legacyStep struct {
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Detail  string          `json:"detail"`
	Minutes json.RawMessage `json:"minutes"`
	Inputs  []string        `json:"inputs"`
	After   []string        `json:"after"`
}

type legacyWorkspace struct {
	Profile   json.RawMessage `json:"profile"`
	Plan      []*string       `json:"plan"`
	Completed []int           `json:"completed"`
	Checked   []string        `json:"checked"`
}

// ImportLegacy accepts the four documented prototype shapes. The caller must
// explicitly select this adapter before parsing an import.
func ImportLegacy(data []byte) (LegacyImport, error) {
	if len(data) > 2*1024*1024 {
		return LegacyImport{}, errors.New("legacy import exceeds 2 MB limit")
	}
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 {
		return LegacyImport{}, errors.New("legacy import is empty")
	}
	sum := sha256.Sum256(data)
	result := LegacyImport{
		Provenance: "legacy_import", Fingerprint: hex.EncodeToString(sum[:]),
		Warnings: []string{"Legacy nutrition, cost, effort and allergen entries are source assertions. An empty allergen or food-group list does not establish absence."},
	}
	var root map[string]json.RawMessage
	var rawRecipes []json.RawMessage
	switch raw[0] {
	case '{':
		if err := json.Unmarshal(raw, &root); err != nil {
			return LegacyImport{}, fmt.Errorf("legacy import: %w", err)
		}
		if _, named := root["format"]; named {
			return LegacyImport{}, errors.New("named formats must be imported as a Nooch backup or recipe collection")
		}
		if versionRaw, versioned := root["schemaVersion"]; versioned {
			var version int
			if err := json.Unmarshal(versionRaw, &version); err != nil || version != 1 {
				return LegacyImport{}, errors.New("unsupported legacy schema version")
			}
			template, warnings, err := legacyTemplate(raw, root)
			if err != nil {
				return LegacyImport{}, err
			}
			result.Template = template
			result.Warnings = append(result.Warnings, warnings...)
		}
		if recipes, wrapped := root["recipes"]; wrapped {
			if err := json.Unmarshal(recipes, &rawRecipes); err != nil || rawRecipes == nil {
				return LegacyImport{}, errors.New("legacy recipes must be an array")
			}
		} else {
			rawRecipes = []json.RawMessage{raw}
		}
	case '[':
		if err := json.Unmarshal(raw, &rawRecipes); err != nil {
			return LegacyImport{}, fmt.Errorf("legacy recipes: %w", err)
		}
	default:
		return LegacyImport{}, errors.New("choose a legacy recipe, recipe collection or prototype workspace JSON file")
	}
	if len(rawRecipes) > 200 {
		return LegacyImport{}, errors.New("legacy import exceeds 200 recipe limit")
	}
	if len(rawRecipes) == 0 && result.Template == nil {
		return LegacyImport{}, errors.New("legacy import contains no recipes")
	}

	names := make(map[string]string, len(rawRecipes))
	for _, source := range rawRecipes {
		item, assertions, warnings, err := convertLegacyRecipe(source)
		if err != nil {
			return LegacyImport{}, err
		}
		if _, seen := names[item.ID]; seen {
			return LegacyImport{}, fmt.Errorf("duplicate legacy recipe ID %q", item.ID)
		}
		names[item.ID] = item.Name
		result.Recipes = append(result.Recipes, item)
		result.Assertions = append(result.Assertions, assertions)
		result.Warnings = append(result.Warnings, warnings...)
	}
	if result.Template != nil {
		result.Template.RecipeNames = names
		for i, id := range result.Template.Plan {
			if id != nil && names[*id] == "" {
				result.Warnings = append(result.Warnings, fmt.Sprintf("Day %d refers to recipe %q, which is absent from this file.", i+1, *id))
			}
		}
	}
	return result, nil
}

func (legacy LegacyImport) RecipeEnvelope() Export {
	return Export{
		Format: "daily.recipes", SchemaVersion: 2,
		ExportID: "legacy-prototype-" + legacy.Fingerprint,
		Scope:    Scope{Kind: "recipe_collection"}, Recipes: legacy.Recipes,
	}
}

func legacyTemplate(raw []byte, root map[string]json.RawMessage) (*LegacyWeekTemplate, []string, error) {
	for _, field := range []string{"profile", "recipes", "plan", "completed", "checked"} {
		if value := root[field]; len(value) == 0 || bytes.Equal(value, []byte("null")) {
			return nil, nil, fmt.Errorf("legacy workspace requires %s", field)
		}
	}
	var workspace legacyWorkspace
	if err := json.Unmarshal(raw, &workspace); err != nil {
		return nil, nil, fmt.Errorf("legacy workspace: %w", err)
	}
	if len(workspace.Plan) != 7 {
		return nil, nil, errors.New("legacy workspace plan must have exactly seven positions")
	}
	for i, choice := range workspace.Plan {
		if choice != nil && strings.TrimSpace(*choice) == "" {
			return nil, nil, fmt.Errorf("legacy workspace day %d must contain a recipe ID or null", i+1)
		}
	}
	for _, day := range workspace.Completed {
		if day < 0 || day > 6 {
			return nil, nil, errors.New("legacy completion indexes must be between 0 and 6")
		}
	}
	var original struct {
		LegacyProfile
		Priorities map[string]json.RawMessage `json:"priorities"`
	}
	if err := json.Unmarshal(workspace.Profile, &original); err != nil {
		return nil, nil, fmt.Errorf("legacy profile: %w", err)
	}
	mapped := original.LegacyProfile
	warnings := []string{"The week has seven undated positions. The legacy profile, completion marks and grocery checks stay with the template as review context."}
	if mapped.Diet != "" {
		values, unmatched := mapLegacyIdentifiers([]string{mapped.Diet}, legacyDiets)
		if len(unmatched) > 0 {
			warnings = append(warnings, fmt.Sprintf("Legacy profile diet %q needs review.", mapped.Diet))
		} else {
			mapped.SuggestedPreset = values[0]
		}
	}
	for _, field := range []struct {
		label  string
		values *[]string
		lookup map[string]string
	}{
		{"food groups", &mapped.ExcludedGroups, legacyGroups},
		{"appliances", &mapped.Appliances, legacyAppliances},
	} {
		values, unmatched := mapLegacyIdentifiers(*field.values, field.lookup)
		if len(unmatched) > 0 {
			warnings = append(warnings, fmt.Sprintf("Legacy profile %s need review: %s.", field.label, strings.Join(unmatched, ", ")))
		}
		*field.values = append(values, unmatched...)
	}
	if len(original.Priorities) > 0 {
		mapped.Priorities = make(map[string]string, len(original.Priorities))
		for _, key := range []string{"cost", "effort", "variety"} {
			if value := original.Priorities[key]; len(value) > 0 {
				canonical, err := legacyDecimal(value)
				if err != nil {
					return nil, nil, fmt.Errorf("legacy profile priority %s: %w", key, err)
				}
				mapped.Priorities[key] = canonical
			}
		}
	}
	return &LegacyWeekTemplate{
		Format: LegacyFormat + ".week-template", Profile: mapped,
		Plan: workspace.Plan, Completed: workspace.Completed, Checked: workspace.Checked,
	}, warnings, nil
}

func convertLegacyRecipe(source json.RawMessage) (Recipe, LegacyRecipeAssertions, []string, error) {
	var item legacyRecipe
	if err := json.Unmarshal(source, &item); err != nil {
		return Recipe{}, LegacyRecipeAssertions{}, nil, fmt.Errorf("legacy recipe: %w", err)
	}
	if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Name) == "" {
		return Recipe{}, LegacyRecipeAssertions{}, nil, errors.New("legacy recipe requires id and name")
	}
	converted, assertions, warnings, err := projectLegacyRecipe(item)
	if err != nil {
		return Recipe{}, LegacyRecipeAssertions{}, nil, fmt.Errorf("legacy recipe %q: %w", item.ID, err)
	}
	return converted, assertions, warnings, nil
}

func projectLegacyRecipe(item legacyRecipe) (Recipe, LegacyRecipeAssertions, []string, error) {
	assertions := LegacyRecipeAssertions{ID: item.ID, Name: item.Name, Reviewed: item.Reviewed, Sample: item.Sample}
	for _, field := range []struct {
		label string
		raw   json.RawMessage
		out   *string
	}{
		{"servings", item.Servings, &assertions.Servings}, {"calories", item.Calories, &assertions.Calories},
		{"protein", item.Protein, &assertions.Protein}, {"cost", item.Cost, &assertions.Cost},
		{"minutes", item.Minutes, &assertions.Minutes},
	} {
		value, err := legacyDecimal(field.raw)
		if err != nil {
			return Recipe{}, assertions, nil, fmt.Errorf("%s: %w", field.label, err)
		}
		*field.out = value
	}

	converted := Recipe{
		ID: item.ID, Revision: 1, Name: item.Name, Notes: item.Notes, SourceURL: item.Source,
		SourceType: "legacy_import", Status: "draft",
	}
	// Retain the prototype's known source fields, including its assertions and
	// raw numeric values. Unknown envelope metadata is never copied to a recipe.
	original, err := json.MarshalIndent(struct {
		Source     legacyRecipe           `json:"source"`
		Assertions LegacyRecipeAssertions `json:"legacyAssertions"`
	}{Source: item, Assertions: assertions}, "", "  ")
	if err != nil {
		return Recipe{}, assertions, nil, err
	}
	converted.OriginalText = string(original)
	if assertions.Servings != "unknown" && assertions.Servings != "0" && !strings.HasPrefix(assertions.Servings, "-") {
		converted.CanonicalYield, converted.ServingUnit = assertions.Servings, "serving"
	}
	if err := fillLegacyMethod(&converted, item); err != nil {
		return Recipe{}, assertions, nil, err
	}
	for _, allergen := range item.Allergens {
		if strings.TrimSpace(allergen) == "" {
			continue
		}
		if converted.AllergenEvidence == nil {
			converted.AllergenEvidence = make(map[string]string)
		}
		converted.AllergenEvidence[allergen] = "legacy_assertion"
	}

	groups, unknownGroups := mapLegacyIdentifiers(item.Groups, legacyGroups)
	appliances, unknownAppliances := mapLegacyIdentifiers(item.Appliances, legacyAppliances)
	converted.Groups, converted.RequiredAppliances = groups, appliances
	if len(converted.Methods) > 0 {
		converted.Methods[0].RequiredAppliances = appliances
	}
	var warnings []string
	if assertions.Servings == "1" {
		warnings = append(warnings, fmt.Sprintf("%s: verify whether the prototype's one-serving value was an intentional yield.", item.Name))
	}
	if item.Sample {
		warnings = append(warnings, fmt.Sprintf("%s: sample recipe values remain illustrative.", item.Name))
	}
	if len(unknownGroups) > 0 {
		warnings = append(warnings, fmt.Sprintf("%s: review legacy food groups %s.", item.Name, strings.Join(unknownGroups, ", ")))
	}
	if len(unknownAppliances) > 0 {
		warnings = append(warnings, fmt.Sprintf("%s: review legacy appliances %s.", item.Name, strings.Join(unknownAppliances, ", ")))
	}
	return converted, assertions, warnings, validatePortableRecipe(converted)
}

func fillLegacyMethod(converted *Recipe, item legacyRecipe) error {
	available := make(map[string]bool, len(item.Items))
	for _, ingredient := range item.Items {
		if strings.TrimSpace(ingredient.ID) == "" || strings.TrimSpace(ingredient.Name) == "" || available[ingredient.ID] {
			return errors.New("ingredient requires a unique ID and a name")
		}
		value, err := legacyDecimal(ingredient.Quantity)
		if err != nil {
			return fmt.Errorf("ingredient %q quantity: %w", ingredient.ID, err)
		}
		available[ingredient.ID] = true
		converted.Ingredients = append(converted.Ingredients, recipe.Ingredient{ID: ingredient.ID, Name: ingredient.Name, Amount: value, Unit: ingredient.Unit})
	}
	if len(item.Steps) == 0 {
		return nil
	}
	method := recipe.Method{ID: "legacy-method", Name: "Legacy steps"}
	for _, step := range item.Steps {
		if _, err := legacyDecimal(step.Minutes); err != nil {
			return fmt.Errorf("step %q minutes: %w", step.ID, err)
		}
		method.Steps = append(method.Steps, recipe.MethodStep{
			ID: step.ID, Title: step.Title, Instruction: step.Detail,
			DependsOn: step.After, Inputs: step.Inputs,
		})
	}
	if err := recipe.ValidateMethod(method, available); err != nil {
		return fmt.Errorf("method: %w", err)
	}
	converted.Methods = []recipe.Method{method}
	return nil
}

var legacyDiets = map[string]string{
	"vegan": "vegan", "vegetarian": "vegetarian", "pescatarian": "pescatarian",
	"omnivore": "everything", "flexitarian": "plant-forward", "custom": "my-own-way",
}
var legacyGroups = map[string]string{"meat": "meat", "fish": "fish", "milk": "milk", "eggs": "eggs", "honey": "honey"}
var legacyAppliances = map[string]string{
	"stove": "stove", "cooktop": "stove", "oven": "oven", "microwave": "microwave",
	"air_fryer": "air_fryer", "air fryer": "air_fryer", "airfryer": "air_fryer",
	"rice_cooker": "rice_cooker", "rice cooker": "rice_cooker",
	"slow_cooker": "slow_cooker", "slow cooker": "slow_cooker", "blender": "blender",
}

func mapLegacyIdentifiers(input []string, lookup map[string]string) (values, unmatched []string) {
	seen := make(map[string]bool, len(input))
	for _, original := range input {
		mapped, ok := lookup[strings.ToLower(strings.TrimSpace(original))]
		if !ok {
			unmatched = append(unmatched, original)
			continue
		}
		if !seen[mapped] {
			values = append(values, mapped)
			seen[mapped] = true
		}
	}
	return values, unmatched
}

// Legacy JSON numbers may have exponents. Move the decimal point lexically to
// avoid a binary float round trip and bound the expanded representation.
func legacyDecimal(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "unknown", nil
	}
	// The outer decoder has already validated the JSON lexeme.
	if raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return "", errors.New("must be a JSON number or null")
	}
	text := strings.ToLower(string(raw))
	if mantissa, exponent, ok := strings.Cut(text, "e"); ok {
		power, err := strconv.Atoi(exponent)
		if err != nil || power < -1024 || power > 1024 {
			return "", errors.New("decimal exponent exceeds the import limit")
		}
		digits := strings.TrimPrefix(mantissa, "-")
		integer, fraction, _ := strings.Cut(digits, ".")
		digits = integer + fraction
		point := len(integer) + power
		switch {
		case point <= 0:
			digits = "0." + strings.Repeat("0", -point) + digits
		case point >= len(digits):
			digits += strings.Repeat("0", point-len(digits))
		default:
			digits = digits[:point] + "." + digits[point:]
		}
		integer, fraction, hasFraction := strings.Cut(digits, ".")
		text = strings.TrimLeft(integer, "0")
		if text == "" {
			text = "0"
		}
		if hasFraction {
			text += "." + fraction
		}
		if strings.HasPrefix(mantissa, "-") {
			text = "-" + text
		}
	}
	if len(text) > 1024 {
		return "", errors.New("decimal exceeds the import limit")
	}
	value, err := decimalx.Parse(text)
	if err != nil {
		return "", err
	}
	return value.String(), nil
}
