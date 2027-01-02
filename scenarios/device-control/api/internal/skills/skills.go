// Package skills owns the declared catalog of coordinate-free device skills.
// A skill is data: typed parameters and an ordered sequence of native session
// step templates. The control plane still validates the selected device
// surface and executes every resolved step through the ordinary flow owner.
package skills

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

//go:embed skills.catalog.json
var embeddedCatalog []byte

const (
	Schema = "device-control.skills.catalog/v1"

	TypeString  = "string"
	TypeInteger = "integer"
	TypeBoolean = "boolean"

	// MaxActions bounds one resolved skill turn. A session batch has its own
	// tighter bound; resolving fails closed before any device step is built.
	MaxActions = 64
)

var (
	skillIDPattern    = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)
	parameterPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	placeholderRegexp = regexp.MustCompile(`\$\{([^}]*)\}`)
	wholePlaceholder  = regexp.MustCompile(`^\$\{([^}]*)\}$`)
)

// Parameter declares one typed skill argument. Every parameter must be either
// required or carry a default, so a skill can always resolve to concrete steps.
type Parameter struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Default     any      `json:"default,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

// Step is one template step. Target and string arguments may carry ${name}
// placeholders; a whole-value placeholder preserves the parameter's typed
// value. Repeat is an integer or a whole-value placeholder resolved to one.
type Step struct {
	Kind      string         `json:"kind"`
	Target    string         `json:"target,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
	Repeat    any            `json:"repeat,omitempty"`
}

// Skill is one named, parameterized workflow.
type Skill struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Category    string      `json:"category,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
	Parameters  []Parameter `json:"parameters,omitempty"`
	Steps       []Step      `json:"steps"`
}

// Catalog is the versioned skill declaration document.
type Catalog struct {
	Schema  string  `json:"schema"`
	Version int     `json:"version"`
	Notice  string  `json:"notice,omitempty"`
	Skills  []Skill `json:"skills"`
}

// RenderedAction is one concrete coordinate-free session action produced by
// resolving a skill. It mirrors the wire shape without coupling this catalog
// package to the control-plane session type.
type RenderedAction struct {
	Kind      string         `json:"kind"`
	Target    string         `json:"target,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

var defaultCatalog = mustParseCatalog(embeddedCatalog)

// DefaultCatalog returns a copy of the embedded catalog.
func DefaultCatalog() Catalog { return cloneCatalog(defaultCatalog) }

// LoadCatalog parses the embedded catalog and, when overlayPath is non-empty,
// merges an operator overlay that may add skills or replace skills with the
// same id. The merged result is validated as one document.
func LoadCatalog(overlayPath string) (Catalog, error) {
	base, err := ParseCatalog(embeddedCatalog)
	if err != nil {
		return Catalog{}, fmt.Errorf("parse built-in skill catalog: %w", err)
	}
	overlayPath = strings.TrimSpace(overlayPath)
	if overlayPath == "" {
		return base, nil
	}
	raw, err := os.ReadFile(overlayPath)
	if err != nil {
		return Catalog{}, fmt.Errorf("read skill catalog overlay: %w", err)
	}
	overlay, err := ParseCatalog(raw)
	if err != nil {
		return Catalog{}, fmt.Errorf("parse skill catalog overlay: %w", err)
	}
	merged := mergeCatalogs(base, overlay)
	if err := validateCatalog(merged); err != nil {
		return Catalog{}, fmt.Errorf("validate merged skill catalog: %w", err)
	}
	return cloneCatalog(merged), nil
}

// ParseCatalog decodes and validates one skill catalog document.
func ParseCatalog(raw []byte) (Catalog, error) {
	var catalog Catalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return Catalog{}, fmt.Errorf("decode skill catalog: %w", err)
	}
	if err := validateCatalog(catalog); err != nil {
		return Catalog{}, err
	}
	return cloneCatalog(catalog), nil
}

func mustParseCatalog(raw []byte) Catalog {
	catalog, err := ParseCatalog(raw)
	if err != nil {
		panic("parse embedded skill catalog: " + err.Error())
	}
	return catalog
}

func validateCatalog(catalog Catalog) error {
	if strings.TrimSpace(catalog.Schema) != Schema {
		return fmt.Errorf("schema must be %q", Schema)
	}
	if catalog.Version < 1 {
		return fmt.Errorf("version must be positive")
	}
	if len(catalog.Skills) == 0 {
		return fmt.Errorf("catalog declares no skills")
	}
	seen := make(map[string]bool, len(catalog.Skills))
	for _, skill := range catalog.Skills {
		if seen[skill.ID] {
			return fmt.Errorf("skill %q is declared more than once", skill.ID)
		}
		seen[skill.ID] = true
		if err := validateSkill(skill); err != nil {
			return fmt.Errorf("skill %q: %w", skill.ID, err)
		}
	}
	return nil
}

func validateSkill(skill Skill) error {
	if !skillIDPattern.MatchString(skill.ID) {
		return fmt.Errorf("id must match %s", skillIDPattern.String())
	}
	if strings.TrimSpace(skill.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if strings.TrimSpace(skill.Description) == "" {
		return fmt.Errorf("description is required")
	}
	if len(skill.Steps) == 0 {
		return fmt.Errorf("declares no steps")
	}
	if len(skill.Steps) > MaxActions {
		return fmt.Errorf("declares %d steps; the bound is %d", len(skill.Steps), MaxActions)
	}
	params := make(map[string]Parameter, len(skill.Parameters))
	for _, parameter := range skill.Parameters {
		if !parameterPattern.MatchString(parameter.Name) {
			return fmt.Errorf("parameter name %q must match %s", parameter.Name, parameterPattern.String())
		}
		if _, exists := params[parameter.Name]; exists {
			return fmt.Errorf("parameter %q is declared more than once", parameter.Name)
		}
		switch parameter.Type {
		case TypeString, TypeInteger, TypeBoolean:
		default:
			return fmt.Errorf("parameter %q has unsupported type %q", parameter.Name, parameter.Type)
		}
		if parameter.Required && parameter.Default != nil {
			return fmt.Errorf("parameter %q cannot be both required and have a default", parameter.Name)
		}
		if !parameter.Required && parameter.Default == nil {
			return fmt.Errorf("parameter %q must be required or declare a default", parameter.Name)
		}
		if parameter.Type == TypeInteger {
			if parameter.Minimum != nil && math.Trunc(*parameter.Minimum) != *parameter.Minimum {
				return fmt.Errorf("parameter %q minimum must be an integer", parameter.Name)
			}
			if parameter.Maximum != nil && math.Trunc(*parameter.Maximum) != *parameter.Maximum {
				return fmt.Errorf("parameter %q maximum must be an integer", parameter.Name)
			}
			if parameter.Minimum != nil && parameter.Maximum != nil && *parameter.Minimum > *parameter.Maximum {
				return fmt.Errorf("parameter %q minimum exceeds its maximum", parameter.Name)
			}
		}
		if len(parameter.Enum) > 0 {
			if parameter.Type != TypeString {
				return fmt.Errorf("parameter %q enum requires type string", parameter.Name)
			}
			if parameter.Default != nil {
				if _, err := normalizeValue(parameter, parameter.Default); err != nil {
					return fmt.Errorf("parameter %q default: %w", parameter.Name, err)
				}
			}
		} else if parameter.Default != nil {
			if _, err := normalizeValue(parameter, parameter.Default); err != nil {
				return fmt.Errorf("parameter %q default: %w", parameter.Name, err)
			}
		}
		params[parameter.Name] = parameter
	}
	for index, step := range skill.Steps {
		op := strategy.Operation(strings.TrimSpace(step.Kind))
		if op.Kind == "" {
			return fmt.Errorf("step %d uses unknown kind %q", index+1, step.Kind)
		}
		if op.Coordinate {
			return fmt.Errorf("step %d kind %q requires coordinates and is unavailable to coordinate-free skills", index+1, step.Kind)
		}
		if op.Confirm {
			return fmt.Errorf("step %d kind %q requires one-shot confirmation outside a session", index+1, step.Kind)
		}
		if _, err := scanTemplate(step.Target, params); err != nil {
			return fmt.Errorf("step %d target: %w", index+1, err)
		}
		if err := scanArguments(step.Arguments, params); err != nil {
			return fmt.Errorf("step %d arguments: %w", index+1, err)
		}
		switch repeat := step.Repeat.(type) {
		case nil:
		case string:
			if _, err := scanTemplate(repeat, params); err != nil {
				return fmt.Errorf("step %d repeat: %w", index+1, err)
			}
		default:
			count, err := asInteger(repeat)
			if err != nil {
				return fmt.Errorf("step %d repeat: %w", index+1, err)
			}
			if count < 1 || count > MaxActions {
				return fmt.Errorf("step %d repeat must be between 1 and %d", index+1, MaxActions)
			}
		}
	}
	return nil
}

func scanArguments(arguments map[string]any, params map[string]Parameter) error {
	for key, value := range arguments {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("argument name cannot be empty")
		}
		switch typed := value.(type) {
		case string:
			if _, err := scanTemplate(typed, params); err != nil {
				return fmt.Errorf("argument %q: %w", key, err)
			}
		case map[string]any:
			if err := scanArguments(typed, params); err != nil {
				return fmt.Errorf("argument %q: %w", key, err)
			}
		case []any:
			for i, item := range typed {
				if text, ok := item.(string); ok {
					if _, err := scanTemplate(text, params); err != nil {
						return fmt.Errorf("argument %q item %d: %w", key, i, err)
					}
				}
			}
		}
	}
	return nil
}

// scanTemplate verifies every placeholder names a declared parameter.
func scanTemplate(template string, params map[string]Parameter) (bool, error) {
	matches := placeholderRegexp.FindAllStringSubmatch(template, -1)
	for _, match := range matches {
		name := strings.TrimSpace(match[1])
		if _, ok := params[name]; !ok {
			return false, fmt.Errorf("unknown parameter placeholder %q", match[0])
		}
	}
	return len(matches) > 0, nil
}

func mergeCatalogs(base, overlay Catalog) Catalog {
	out := Catalog{Schema: base.Schema, Version: max(base.Version, overlay.Version), Notice: base.Notice, Skills: cloneSkills(base.Skills)}
	for _, candidate := range overlay.Skills {
		replaced := false
		for i := range out.Skills {
			if out.Skills[i].ID == candidate.ID {
				out.Skills[i] = cloneSkill(candidate)
				replaced = true
				break
			}
		}
		if !replaced {
			out.Skills = append(out.Skills, cloneSkill(candidate))
		}
	}
	return out
}

// Clone returns a deep copy of the catalog.
func (c Catalog) Clone() Catalog { return cloneCatalog(c) }

// Find returns one declared skill by id.
func (c Catalog) Find(id string) (Skill, bool) {
	id = strings.TrimSpace(id)
	for _, skill := range c.Skills {
		if skill.ID == id {
			return cloneSkill(skill), true
		}
	}
	return Skill{}, false
}

// Resolve validates arguments against the declared parameters and renders
// concrete coordinate-free actions. Defaults apply, unknown or ill-typed
// arguments fail closed, and the resolved action count is bounded.
func (c Catalog) Resolve(id string, values map[string]any) (Skill, []RenderedAction, error) {
	skill, ok := c.Find(id)
	if !ok {
		return Skill{}, nil, fmt.Errorf("unknown device skill %q", id)
	}
	params := make(map[string]Parameter, len(skill.Parameters))
	for _, parameter := range skill.Parameters {
		params[parameter.Name] = parameter
	}
	for name := range values {
		if _, ok := params[name]; !ok {
			return Skill{}, nil, fmt.Errorf("skill %q does not declare argument %q", id, name)
		}
	}
	resolved := make(map[string]any, len(params))
	for _, parameter := range skill.Parameters {
		value, supplied := values[parameter.Name]
		if !supplied {
			if parameter.Default != nil {
				value = cloneAny(parameter.Default)
			} else if parameter.Required {
				return Skill{}, nil, fmt.Errorf("skill %q requires argument %q", id, parameter.Name)
			} else {
				continue
			}
		}
		normalized, err := normalizeValue(parameter, value)
		if err != nil {
			return Skill{}, nil, fmt.Errorf("skill %q argument %q: %w", id, parameter.Name, err)
		}
		resolved[parameter.Name] = normalized
	}
	actions := make([]RenderedAction, 0, len(skill.Steps))
	for index, step := range skill.Steps {
		repeat, err := resolveRepeat(step.Repeat, resolved)
		if err != nil {
			return Skill{}, nil, fmt.Errorf("skill %q step %d repeat: %w", id, index+1, err)
		}
		targetValue, err := renderTemplate(step.Target, resolved)
		if err != nil {
			return Skill{}, nil, fmt.Errorf("skill %q step %d target: %w", id, index+1, err)
		}
		target := ""
		if targetValue != nil {
			text, ok := targetValue.(string)
			if !ok {
				return Skill{}, nil, fmt.Errorf("skill %q step %d target must resolve to a string", id, index+1)
			}
			target = text
		}
		arguments := make(map[string]any, len(step.Arguments))
		for key, value := range step.Arguments {
			rendered, err := renderValue(value, resolved)
			if err != nil {
				return Skill{}, nil, fmt.Errorf("skill %q step %d argument %q: %w", id, index+1, key, err)
			}
			arguments[key] = rendered
		}
		for range repeat {
			if len(actions) >= MaxActions {
				return Skill{}, nil, fmt.Errorf("skill %q resolves to more than %d actions", id, MaxActions)
			}
			actions = append(actions, RenderedAction{Kind: step.Kind, Target: target, Arguments: cloneArguments(arguments)})
		}
	}
	if len(actions) == 0 {
		return Skill{}, nil, fmt.Errorf("skill %q resolved to no actions", id)
	}
	return skill, actions, nil
}

func resolveRepeat(raw any, values map[string]any) (int, error) {
	if raw == nil {
		return 1, nil
	}
	if text, ok := raw.(string); ok {
		rendered, err := renderTemplate(text, values)
		if err != nil {
			return 0, err
		}
		count, err := asInteger(rendered)
		if err != nil {
			return 0, err
		}
		if count < 1 || count > MaxActions {
			return 0, fmt.Errorf("repeat must be between 1 and %d", MaxActions)
		}
		return count, nil
	}
	count, err := asInteger(raw)
	if err != nil {
		return 0, err
	}
	if count < 1 || count > MaxActions {
		return 0, fmt.Errorf("repeat must be between 1 and %d", MaxActions)
	}
	return count, nil
}

func normalizeValue(parameter Parameter, value any) (any, error) {
	switch parameter.Type {
	case TypeString:
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("must be a string")
		}
		if parameter.Required && strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("must not be empty")
		}
		if len(parameter.Enum) > 0 && !slices.Contains(parameter.Enum, text) {
			return nil, fmt.Errorf("must be one of %s", strings.Join(parameter.Enum, ", "))
		}
		return text, nil
	case TypeInteger:
		number, err := asInteger(value)
		if err != nil {
			return nil, err
		}
		if parameter.Minimum != nil && float64(number) < *parameter.Minimum {
			return nil, fmt.Errorf("must be at least %s", formatNumber(*parameter.Minimum))
		}
		if parameter.Maximum != nil && float64(number) > *parameter.Maximum {
			return nil, fmt.Errorf("must be at most %s", formatNumber(*parameter.Maximum))
		}
		return float64(number), nil
	case TypeBoolean:
		flag, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("must be a boolean")
		}
		return flag, nil
	default:
		return nil, fmt.Errorf("unsupported parameter type %q", parameter.Type)
	}
}

func asInteger(value any) (int, error) {
	var number float64
	switch typed := value.(type) {
	case float64:
		number = typed
	case float32:
		number = float64(typed)
	case int:
		number = float64(typed)
	case int64:
		number = float64(typed)
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, fmt.Errorf("must be an integer")
		}
		number = parsed
	default:
		return 0, fmt.Errorf("must be an integer")
	}
	if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) || number < math.MinInt32 || number > math.MaxInt32 {
		return 0, fmt.Errorf("must be an integer")
	}
	return int(number), nil
}

func renderTemplate(template string, values map[string]any) (any, error) {
	if template == "" {
		return "", nil
	}
	if match := wholePlaceholder.FindStringSubmatch(template); match != nil {
		name := strings.TrimSpace(match[1])
		value, ok := values[name]
		if !ok {
			return nil, fmt.Errorf("parameter %q has no resolved value", name)
		}
		return cloneAny(value), nil
	}
	var renderErr error
	rendered := placeholderRegexp.ReplaceAllStringFunc(template, func(match string) string {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "${"), "}"))
		value, ok := values[name]
		if !ok {
			renderErr = fmt.Errorf("parameter %q has no resolved value", name)
			return match
		}
		return formatValue(value)
	})
	if renderErr != nil {
		return nil, renderErr
	}
	return rendered, nil
}

func renderValue(value any, values map[string]any) (any, error) {
	switch typed := value.(type) {
	case string:
		return renderTemplate(typed, values)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, nested := range typed {
			rendered, err := renderValue(nested, values)
			if err != nil {
				return nil, fmt.Errorf("argument %q: %w", key, err)
			}
			out[key] = rendered
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			rendered, err := renderValue(item, values)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			out[i] = rendered
		}
		return out, nil
	default:
		return cloneAny(value), nil
	}
}

func formatValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return formatNumber(typed)
	default:
		return fmt.Sprint(value)
	}
}

func formatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func cloneCatalog(catalog Catalog) Catalog {
	out := catalog
	out.Skills = cloneSkills(catalog.Skills)
	return out
}

func cloneSkills(in []Skill) []Skill {
	if len(in) == 0 {
		return nil
	}
	out := make([]Skill, len(in))
	for i, skill := range in {
		out[i] = cloneSkill(skill)
	}
	return out
}

func cloneSkill(skill Skill) Skill {
	out := skill
	out.Tags = append([]string(nil), skill.Tags...)
	if len(skill.Parameters) > 0 {
		out.Parameters = make([]Parameter, len(skill.Parameters))
		for i, parameter := range skill.Parameters {
			copied := parameter
			copied.Enum = append([]string(nil), parameter.Enum...)
			copied.Default = cloneAny(parameter.Default)
			if parameter.Minimum != nil {
				minimum := *parameter.Minimum
				copied.Minimum = &minimum
			}
			if parameter.Maximum != nil {
				maximum := *parameter.Maximum
				copied.Maximum = &maximum
			}
			out.Parameters[i] = copied
		}
	}
	if len(skill.Steps) > 0 {
		out.Steps = make([]Step, len(skill.Steps))
		for i, step := range skill.Steps {
			out.Steps[i] = Step{Kind: step.Kind, Target: step.Target, Repeat: cloneAny(step.Repeat)}
			if step.Arguments != nil {
				out.Steps[i].Arguments = cloneArguments(step.Arguments)
			}
		}
	}
	return out
}

func cloneArguments(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = cloneAny(value)
	}
	return out
}

func cloneAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneArguments(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneAny(item)
		}
		return out
	default:
		return value
	}
}
