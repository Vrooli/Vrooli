package media

import (
	"fmt"
	"strconv"
	"strings"
)

// Fractions parses normalized points, rectangles and tolerances. Comparing
// both ends of the interval also rejects NaN and infinities.
func Fractions(flag, raw string, count int) ([]float64, error) {
	fields := strings.Split(raw, ",")
	if len(fields) != count {
		return nil, fmt.Errorf("--%s expects %d value(s) in 0..1", flag, count)
	}
	values := make([]float64, count)
	for i, field := range fields {
		v, err := strconv.ParseFloat(strings.TrimSpace(field), 64)
		if err != nil || !(v >= 0 && v <= 1) {
			return nil, fmt.Errorf("--%s %q: values must be in 0..1", flag, raw)
		}
		values[i] = v
	}
	return values, nil
}
func Tolerance(raw string) (float64, error) {
	if raw == "" {
		return 0, nil
	}
	v, err := Fractions("tolerance", raw, 1)
	if err != nil {
		return 0, err
	}
	return v[0], nil
}

func Warnings(warnings []string) []string {
	out := make([]string, len(warnings))
	for i, w := range warnings {
		out[i] = "warning: " + w
	}
	return out
}
