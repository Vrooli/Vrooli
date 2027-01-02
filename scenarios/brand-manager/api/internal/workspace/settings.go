package workspace

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
)

func (s *store) putSettings(b doc, guard revisionGuard) error {
	if err := validateSettings(b); err != nil {
		return err
	}
	writes.RLock()
	defer writes.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.root, "settings.json")
	current, err := read(path)
	if errors.Is(err, fs.ErrNotExist) {
		// The editor receives the empty object's revision before the first save.
		if guard.match != "" {
			current = doc{}
		}
	} else if err != nil {
		return err
	}
	if err = guard.check(current); err != nil {
		return err
	}
	return save(path, b, false)
}

// Settings are extensible. Check the collections the editor iterates or merges
// on startup without dropping unknown preferences from a newer client.
func validateSettings(b doc) error {
	for _, validate := range []func(doc) error{
		validatePolicySettings, validateSettingCollections, validateActivity, validateFamilies, validateExportTypes,
	} {
		if err := validate(b); err != nil {
			return err
		}
	}
	if conflicts, ok := b["conflicts"]; ok && !listOf(conflicts, validConflict) {
		return invalidDocument("Supply conflicts as a list of name checks.")
	}
	if b["light"] != nil {
		point, _ := b["light"].([]any)
		if len(point) != 2 || !listOf(point, func(v any) bool { _, ok := v.(float64); return ok }) {
			return invalidDocument("Supply two light coordinates or null.")
		}
	}
	if err := new(DrawingBudget).applySettings(b); err != nil {
		return invalidDocument("Set the monthly drawing limit to a whole dollar amount from 0 to 50.")
	}
	return nil
}

func validateSettingCollections(b doc) error {
	for _, key := range []string{"disabledTypes", "knownApps"} {
		if v, ok := b[key]; ok && !listOf(v, isString) {
			return invalidDocument("Supply " + key + " as a list of names.")
		}
	}
	for _, key := range []string{"families", "activity", "house", "customTypes", "lnp"} {
		if v, ok := b[key]; ok && !isObject(v) {
			return invalidDocument("Supply " + key + " as an object.")
		}
	}
	return nil
}

func validateFamilies(b doc) error {
	families, _ := b["families"].(doc)
	for _, v := range families {
		f, _ := v.(doc)
		if !listOf(f["ids"], isString) {
			return invalidDocument("Supply a list of brand IDs in each family's ids field.")
		}
		if !isString(f["n"]) || !isObject(f["bg"]) {
			return invalidDocument("Supply a name (n) and background (bg) for each family.")
		}
	}
	return nil
}

func validateExportTypes(b doc) error {
	types, _ := b["customTypes"].(doc)
	for _, v := range types {
		t, _ := v.([]any)
		if len(t) < 3 || !isString(t[0]) || !isString(t[1]) || !listOf(t[2], validExportFile) {
			return invalidDocument("Supply a name, icon and file list for each custom export type.")
		}
	}
	return nil
}

func validExportFile(v any) bool {
	row, _ := v.([]any)
	return len(row) >= 3 && isString(row[0]) && number(row[1]) > 0 && isString(row[2])
}

func validateActivity(b doc) error {
	activity, _ := b["activity"].(doc)
	for _, key := range []string{"need", "run"} {
		if v, ok := activity[key]; ok && !listOf(v, isObject) {
			return invalidDocument("Supply activity." + key + " as a list of entries.")
		}
	}
	if done, ok := activity["done"]; ok && !listOf(done, func(v any) bool {
		row, _ := v.([]any)
		return len(row) >= 3 && isString(row[0]) && isString(row[1]) && isString(row[2])
	}) {
		return invalidDocument("Supply activity.done as rows of event, date and brand ID.")
	}
	return nil
}

// A malformed policy can stop catalog loads and scheduled backups. Match
// encoding/json's case-insensitive lookup when checking their typed fields.
func validatePolicySettings(b doc) error {
	for name, v := range b {
		key := strings.ToLower(name)
		switch key {
		case "second", "stop", "when_app", "when_ok", "when_night", "backup":
			if !isBool(v) {
				return invalidDocument("Set " + key + " to true or false.")
			}
		case "copies", "bin":
			if !isString(v) {
				return invalidDocument("Supply " + key + " as a string of days.")
			}
		case "outside":
			if !listOf(v, isString) {
				return invalidDocument("Supply outside as a list of scenario names.")
			}
		case "m", "muted":
			if err := validateTextMap(key, v); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateTextMap(key string, v any) error {
	values, ok := v.(doc)
	if !ok {
		return invalidDocument("Supply " + key + " as an object.")
	}
	for _, value := range values {
		if !isString(value) {
			return invalidDocument("Use text values in " + key + ".")
		}
	}
	return nil
}

func validConflict(v any) bool {
	row, _ := v.(doc)
	return isString(row["name"]) && isString(row["note"])
}
