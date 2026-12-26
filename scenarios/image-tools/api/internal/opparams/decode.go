package opparams

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// Persisted jobs include shared fields beyond the operation's controls.
// Generated bindings select the declared ones in a stable order.
type decoder struct {
	op     string
	values map[string]string
	err    error
}

// Retain the first error and stop assigning values after a parse failure.
// The empty string means the caller left the value at its default.
func read[T any](d *decoder, key string, dst *T, parse func(string) (T, error)) {
	raw := d.values[key]
	if d.err != nil || raw == "" {
		return
	}
	v, err := parse(raw)
	if err != nil {
		d.err = fmt.Errorf("%s: %s: %w", d.op, key, err)
		return
	}
	*dst = v
}

func optional[T any](parse func(string) (T, error)) func(string) (*T, error) {
	return func(raw string) (*T, error) {
		v, err := parse(raw)
		return &v, err
	}
}

func parseJSON[T any](raw string) (T, error) {
	var v T
	err := json.Unmarshal([]byte(raw), &v)
	return v, err
}

func parseText(raw string) (string, error) { return raw, nil }

func parseNumber(raw string) (float64, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("expected a finite number, got %q", raw)
	}
	return v, err
}
