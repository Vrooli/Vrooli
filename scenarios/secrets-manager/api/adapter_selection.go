package main

import (
	"encoding/json"
	"io"
	"strings"
)

// One service can look after several accounts. Never resolve ambiguous
// configuration by array order. Callers still verify the origin, user and
// operation-specific settings before using the selected adapter.
func selectAdapter[T any](raw string, matches func(T) bool) (T, bool) {
	var zero T
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return zero, false
	}
	if strings.HasPrefix(raw, "{") {
		raw = "[" + raw + "]"
	}
	var profiles []T
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&profiles) != nil || decoder.Decode(new(any)) != io.EOF {
		return zero, false
	}
	var chosen T
	found := false
	for _, profile := range profiles {
		if matches(profile) {
			if found {
				return zero, false
			}
			chosen, found = profile, true
		}
	}
	return chosen, found
}
