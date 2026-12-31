package delivery

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// editField touches only the selected member of an already parsed object.
// Re-encoding the whole service manifest would reorder hundreds of unrelated
// lines and escape shell commands. A nil replacement removes the member.
func editField(raw []byte, key string, value json.RawMessage) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("expected JSON object")
	}
	for d.More() {
		before := int(d.InputOffset())
		field, err := d.Token()
		if err != nil {
			return nil, err
		}
		var current json.RawMessage
		if err = d.Decode(&current); err != nil {
			return nil, err
		}
		if field != key {
			continue
		}
		end := int(d.InputOffset())
		start := end - len(current)
		if value == nil {
			start = before
			if bytes.Equal(bytes.TrimSpace(raw[:before]), []byte("{")) && d.More() {
				end += bytes.IndexByte(raw[end:], ',') + 1
			}
		}
		return bytes.Join([][]byte{raw[:start], value, raw[end:]}, nil), nil
	}
	return insertField(raw, int(d.InputOffset()), key, value), nil
}

func insertField(raw []byte, end int, key string, value json.RawMessage) []byte {
	if value == nil {
		return raw
	}

	insert := []byte(",\n  ")
	if bytes.Equal(bytes.TrimSpace(raw[:end]), []byte("{")) {
		insert = []byte("\n  ")
	}
	label, _ := json.Marshal(key)
	return bytes.Join([][]byte{raw[:end], insert, label, []byte(": "), value, raw[end:]}, nil)
}

type binding struct {
	Brand   string
	Version int
	Targets []string
}

func readService(raw []byte) (json.RawMessage, binding, error) {
	var previous binding
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return nil, previous, errors.New("invalid service.json")
	}
	if b := doc["branding"]; b != nil {
		if err := json.Unmarshal(b, &previous); err != nil {
			return nil, previous, err
		}
	}
	return doc["service"], previous, nil
}

func updateService(raw, config []byte, targets []string, q request) ([]byte, error) {
	updated := raw
	var err error
	if !slices.Contains(targets, "web-public-v1") {
		targets = append(targets, "web-public-v1")
	}
	if config != nil {
		label, _ := json.Marshal(q.Name)
		meta, e := editField(config, "displayName", label)
		if e != nil {
			return nil, e
		}
		updated, err = editField(raw, "service", meta)
		if err != nil {
			return nil, err
		}
	}

	branding, err := json.Marshal(map[string]any{"brand": q.Brand, "version": q.Version, "targets": targets})
	if err != nil {
		return nil, err
	}
	return editField(updated, "branding", branding)
}
