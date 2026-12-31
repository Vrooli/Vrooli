package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// ValidatePreferences guards the persisted workspace boundary. Photos,
// billing sessions and Hub recipient rules each have separate owners.
func ValidatePreferences(state json.RawMessage) error {
	var doc struct{ Prefs map[string]json.RawMessage }
	if json.Unmarshal(state, &doc) != nil || doc.Prefs == nil {
		return errors.New("Supply workspace preferences.")
	}
	for key, value := range doc.Prefs {
		if err := validatePreference(key, value); err != nil {
			return err
		}
	}
	return nil
}

var badPreference = errors.New("Invalid workspace preference. Review the profile, appearance and integrations.")

func validatePreference(key string, value json.RawMessage) error {
	if bytes.Equal(value, []byte("null")) {
		return badPreference
	}
	switch key {
	case "name", "theme", "colour", "lang":
		return validateProfile(key, value)
	case "apps":
		return validateApps(value)
	case "still", "deliverAlerts":
		var on bool
		if json.Unmarshal(value, &on) != nil {
			return badPreference
		}
	case "zone", "gap": // The scheduling validator owns the zone and interval.
	default:
		return errors.New("Only workspace settings may be stored with a campaign.")
	}
	return nil
}

func validateProfile(key string, value json.RawMessage) error {
	switch key {
	case "name":
		return validateName(value)
	case "theme":
		var theme string
		if json.Unmarshal(value, &theme) != nil || !slices.Contains([]string{"Light", "Dark", "System"}, theme) {
			return badPreference
		}
	case "colour":
		if !validColour(value) {
			return badPreference
		}
	case "lang":
		if string(value) != `"English"` {
			return badPreference
		}
	}
	return nil
}

func validateName(value json.RawMessage) error {
	var name string
	if json.Unmarshal(value, &name) != nil || strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 42 {
		return errors.New("Enter a profile name up to 42 characters.")
	}
	return nil
}

func validColour(value json.RawMessage) bool {
	var index int
	return json.Unmarshal(value, &index) == nil && index >= 0 && index <= 4
}

func validateApps(value json.RawMessage) error {
	var enabled map[string]bool
	if json.Unmarshal(value, &enabled) != nil {
		return badPreference
	}
	for app := range enabled {
		if _, known := scenarios[app]; !known || app == "Notification Hub" {
			return badPreference
		}
	}
	if enabled["Vrooli Mail"] && !enabled["Secrets Manager"] {
		return errors.New("Enable Secrets Manager before Vrooli Mail.")
	}
	return nil
}
