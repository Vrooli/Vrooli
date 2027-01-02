package ai

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

type controlSpec struct {
	Flag, Field, Kind string
	Min, Max          float64
	Choices, Requires []string
}

// Only declared settings travel in op_params. Omission keeps the provider's
// default, including any setting the caller supplied through --op-params.
func (spec submitSpec) controls(ctx cliapp.RunContext) (map[string]any, error) {
	var values map[string]any
	for _, c := range spec.Controls {
		var value any
		switch c.Kind {
		case "boolean", "inverted":
			if !boolOr(ctx, c.Flag) {
				continue
			}
			value = c.Kind == "boolean"
		default:
			raw := flagOr(ctx, c.Flag)
			if raw == "" {
				continue
			}
			parsed, err := c.parse(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid --%s %q: %w", c.Flag, raw, err)
			}
			value = parsed
		}
		for _, requires := range c.Requires {
			if !boolOr(ctx, requires) {
				return nil, fmt.Errorf("--%s requires --%s", c.Flag, requires)
			}
		}
		if values == nil {
			values = map[string]any{}
		}
		values[c.Field] = value
	}
	return values, nil
}

func (c controlSpec) parse(raw string) (any, error) {
	canonical := func(s string) string { return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "-", "_") }
	if len(c.Choices) > 0 {
		raw = canonical(raw)
		if !slices.Contains(c.Choices, raw) {
			return nil, fmt.Errorf("expected one of %s", strings.Join(c.Choices, ", "))
		}
	}
	switch c.Kind {
	case "string":
		return raw, nil
	case "integer", "number":
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || (c.Kind == "integer" && math.Trunc(n) != n) {
			return nil, fmt.Errorf("expected %s", c.Kind)
		}
		if c.Max > c.Min && (n < c.Min || n > c.Max) {
			return nil, fmt.Errorf("expected %g..%g", c.Min, c.Max)
		}
		return n, nil
	case "strings":
		var values []any
		for _, item := range strings.Split(raw, ",") {
			if label := canonical(item); label != "" {
				values = append(values, label)
			}
		}
		return values, nil
	case "numbers":
		var values []any
		for _, item := range strings.Split(raw, ",") {
			n, err := strconv.ParseFloat(strings.TrimSpace(item), 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
				return nil, fmt.Errorf("expected non-negative coordinates")
			}
			values = append(values, n)
		}
		if len(values) != 4 {
			return nil, fmt.Errorf("expected x0,y0,x1,y1 in pixels")
		}
		return values, nil
	default:
		return nil, fmt.Errorf("unknown control type %s", c.Kind)
	}
}
