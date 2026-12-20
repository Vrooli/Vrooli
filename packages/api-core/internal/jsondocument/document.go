// Package jsondocument parses bounded source documents without losing integer
// precision or silently accepting ambiguous object keys.
package jsondocument

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"
)

// ParseObject accepts exactly one UTF-8 object within the supplied byte limit.
func ParseObject(data []byte, limit int) (map[string]any, error) {
	if len(data) > limit || !utf8.Valid(data) {
		return nil, fmt.Errorf("document must be bounded UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := readValue(decoder, 0)
	if err != nil {
		return nil, fmt.Errorf("parse JSON: %w", err)
	}
	doc, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("document must be a JSON object")
	}
	if _, err = decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected content after JSON object")
	}
	return doc, nil
}

func readValue(d *json.Decoder, depth int) (any, error) {
	if depth > 100 {
		return nil, fmt.Errorf("JSON nesting limit exceeded")
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		fields := map[string]any{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return nil, err
			}
			key, ok := k.(string)
			if !ok {
				return nil, fmt.Errorf("invalid JSON key")
			}
			if _, exists := fields[key]; exists {
				return nil, fmt.Errorf("duplicate JSON field")
			}
			value, err := readValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			fields[key] = value
		}
		_, err = d.Token()
		return fields, err
	case json.Delim('['):
		items := []any{}
		for d.More() {
			value, err := readValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, value)
		}
		_, err = d.Token()
		return items, err
	default:
		return token, nil
	}
}
