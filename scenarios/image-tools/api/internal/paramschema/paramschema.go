// Package paramschema compiles the manifest's JSON Schema subset once for
// validation, parameter decoding and preset checks. Unknown keywords fail
// compilation so a misspelling cannot disable a constraint.
package paramschema

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Schema is a read-only view of one compiled parameter contract.
type Schema struct{ root *node }

type node struct {
	Type                 string           `json:"type"`
	Title                string           `json:"title"`
	Description          string           `json:"description"`
	Default              json.RawMessage  `json:"default"`
	Enum                 []any            `json:"enum"`
	Minimum              *float64         `json:"minimum"`
	Maximum              *float64         `json:"maximum"`
	MinLength            *int             `json:"minLength"`
	MaxLength            *int             `json:"maxLength"`
	Pattern              string           `json:"pattern"`
	MaxItems             *int             `json:"maxItems"`
	Items                *node            `json:"items"`
	Properties           map[string]*node `json:"properties"`
	Required             []string         `json:"required"`
	AdditionalProperties *bool            `json:"additionalProperties"`

	// These two relational rules are specific to image operations.
	RequiresTrue map[string][]string `json:"requiresTrue"`
	WithinFrame  *bool               `json:"withinFrame"`
	pattern      *regexp.Regexp
	names        []string
	dependencies []dependency
}

func (s *Schema) Kind() string              { return s.root.Type }
func (s *Schema) Names() []string           { return slices.Clone(s.root.names) }
func (s *Schema) Required(name string) bool { return slices.Contains(s.root.Required, name) }
func (s *Schema) Property(name string) *Schema {
	if s == nil || s.root.Properties[name] == nil {
		return nil
	}
	return &Schema{s.root.Properties[name]}
}
func (s *Schema) Items() *Schema {
	if s == nil || s.root.Items == nil {
		return nil
	}
	return &Schema{s.root.Items}
}

// Choices returns the string enum on a selector or its array elements.
func (s *Schema) Choices() []string {
	if s == nil {
		return nil
	}
	if s.Kind() == "array" {
		return s.Items().Choices()
	}
	var choices []string
	for _, v := range s.root.Enum {
		str, ok := v.(string)
		if !ok {
			return nil
		}
		choices = append(choices, str)
	}
	return choices
}

// Compile parses and validates an object contract, including nested shapes.
func Compile(raw []byte) (*Schema, error) {
	if !json.Valid(raw) {
		return nil, fmt.Errorf("paramschema: invalid JSON")
	}
	var root node
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&root); err != nil {
		return nil, fmt.Errorf("paramschema: parse: %w", err)
	}
	if root.Type != "object" {
		return nil, fmt.Errorf("paramschema: expected an object schema")
	}
	if err := root.compile("schema"); err != nil {
		return nil, fmt.Errorf("paramschema: %w", err)
	}
	return &Schema{&root}, nil
}

func inverted[T cmp.Ordered](lower, upper *T) bool {
	return lower != nil && upper != nil && *lower > *upper
}

func (n *node) compile(path string) error {
	if n == nil {
		return fmt.Errorf("%s needs a schema", path)
	}
	switch n.Type {
	case "object":
		return n.compileObject(path)
	case "array":
		if n.MaxItems != nil && *n.MaxItems < 0 {
			return fmt.Errorf("%s.maxItems must be non-negative", path)
		}
		return n.Items.compile(path + ".items")
	case "number", "integer":
		if inverted(n.Minimum, n.Maximum) {
			return fmt.Errorf("%s.minimum exceeds maximum", path)
		}
	case "boolean":
	case "string":
		return n.compileString(path)
	default:
		return fmt.Errorf("%s.type %q is not supported", path, n.Type)
	}
	return nil
}

func (n *node) compileString(path string) error {
	if n.MinLength != nil && *n.MinLength < 0 || n.MaxLength != nil && *n.MaxLength < 0 {
		return fmt.Errorf("%s length limits must be non-negative", path)
	}
	if inverted(n.MinLength, n.MaxLength) {
		return fmt.Errorf("%s.minLength exceeds maxLength", path)
	}
	if n.Pattern != "" {
		pattern, err := regexp.Compile(n.Pattern)
		if err != nil {
			return fmt.Errorf("%s.pattern: %w", path, err)
		}
		n.pattern = pattern
	}
	return nil
}

func (n *node) compileObject(path string) error {
	if n.WithinFrame != nil && !*n.WithinFrame {
		return fmt.Errorf("%s.withinFrame must be true", path)
	}
	n.names = slices.Sorted(maps.Keys(n.Properties))
	for _, name := range n.names {
		if err := n.Properties[name].compile(path + ".properties." + name); err != nil {
			return err
		}
	}
	return n.compileRequirements(path)
}

type dependency struct{ field, flag string }

func (n *node) compileRequirements(path string) error {
	fields := slices.Sorted(maps.Keys(n.RequiresTrue))
	for _, name := range slices.Concat(n.Required, fields) {
		if n.Properties[name] == nil {
			return fmt.Errorf("%s: %q is not a declared property", path, name)
		}
	}
	for _, name := range fields {
		if len(n.RequiresTrue[name]) == 0 {
			return fmt.Errorf("%s.requiresTrue.%s cannot be empty", path, name)
		}
		for _, flag := range n.RequiresTrue[name] {
			if p := n.Properties[flag]; p == nil || p.Type != "boolean" {
				return fmt.Errorf("%s.requiresTrue.%s: %q must name a boolean property", path, name, flag)
			}
			n.dependencies = append(n.dependencies, dependency{name, flag})
		}
	}
	return nil
}

// Validate checks values in deterministic order, preserving full field paths.
func (s *Schema) Validate(values map[string]any) error { return s.root.object(values, "") }

func (n *node) checkFields(values map[string]any, prefix string) error {
	if n.AdditionalProperties != nil && !*n.AdditionalProperties {
		var unknown []string
		for k := range values {
			if n.Properties[k] == nil {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			slices.Sort(unknown)
			return fmt.Errorf("paramschema: unknown parameter(s) %s%s", prefix, strings.Join(unknown, ", "))
		}
	}
	for _, name := range n.Required {
		if _, present := values[name]; !present {
			return fmt.Errorf("paramschema: %s%s is required", prefix, name)
		}
	}
	return nil
}

func (n *node) object(values map[string]any, path string) error {
	prefix := path
	if path != "" {
		prefix += "."
	}
	if err := n.checkFields(values, prefix); err != nil {
		return err
	}
	for _, d := range n.dependencies {
		if _, present := values[d.field]; present && values[d.flag] != true {
			return fmt.Errorf("paramschema: %s%s requires %s%s=true", prefix, d.field, prefix, d.flag)
		}
	}
	for _, name := range n.names {
		if val, present := values[name]; present {
			if err := n.Properties[name].validate(val, prefix+name); err != nil {
				return err
			}
		}
	}
	if n.WithinFrame != nil {
		return validateWithinFrame(values, path)
	}
	return nil
}

func validateWithinFrame(values map[string]any, path string) error {
	for _, axis := range [][2]string{{"x", "width"}, {"y", "height"}} {
		start, ok := values[axis[0]].(float64)
		size, hasSize := values[axis[1]].(float64)
		if !ok || !hasSize {
			return fmt.Errorf("paramschema: %s must have numeric x, y, width and height", path)
		}
		if !(start >= 0 && size > 0 && start+size <= 1) {
			return fmt.Errorf("paramschema: %s must have positive area within normalized 0..1 coordinates", path)
		}
	}
	return nil
}

func (n *node) validate(value any, path string) error {
	if len(n.Enum) > 0 && !slices.ContainsFunc(n.Enum, func(v any) bool { return reflect.DeepEqual(value, v) }) {
		return fmt.Errorf("paramschema: %s must be one of %v", path, n.Enum)
	}
	switch n.Type {
	case "object":
		m, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("paramschema: %s must be an object", path)
		}
		return n.object(m, path)
	case "array":
		return n.array(value, path)
	case "number", "integer":
		return n.number(value, path)
	case "string":
		return n.text(value, path)
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("paramschema: %s must be a boolean", path)
		}
	}
	return nil
}

func (n *node) array(value any, path string) error {
	arr, ok := value.([]any)
	if !ok {
		return fmt.Errorf("paramschema: %s must be an array", path)
	}
	if n.MaxItems != nil && len(arr) > *n.MaxItems {
		return fmt.Errorf("paramschema: %s must have at most %v items", path, *n.MaxItems)
	}
	for i, item := range arr {
		if err := n.Items.validate(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

func (n *node) number(value any, path string) error {
	v, ok := value.(float64)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("paramschema: %s must be a finite number", path)
	}
	if n.Type == "integer" && v != math.Trunc(v) {
		return fmt.Errorf("paramschema: %s must be an integer", path)
	}
	if n.Minimum != nil && v < *n.Minimum {
		return fmt.Errorf("paramschema: %s must be >= %v", path, *n.Minimum)
	}
	if n.Maximum != nil && v > *n.Maximum {
		return fmt.Errorf("paramschema: %s must be <= %v", path, *n.Maximum)
	}
	return nil
}

func (n *node) text(value any, path string) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("paramschema: %s must be a string", path)
	}
	length := utf8.RuneCountInString(text)
	if n.MinLength != nil && length < *n.MinLength {
		return fmt.Errorf("paramschema: %s must be at least %v characters", path, *n.MinLength)
	}
	if n.MaxLength != nil && length > *n.MaxLength {
		return fmt.Errorf("paramschema: %s must be at most %v characters", path, *n.MaxLength)
	}
	if n.pattern != nil && !n.pattern.MatchString(text) {
		return fmt.Errorf("paramschema: %s must match %q", path, n.Pattern)
	}
	return nil
}

// RequiresTrue lists switches required by a control, in declaration order.
func (s *Schema) RequiresTrue(name string) []string { return slices.Clone(s.root.RequiresTrue[name]) }
