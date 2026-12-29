package windowsevidence

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/vrooli/api-core/internal/jsondocument"
)

// MaxStrictJSONBytes bounds every evidence, case, event and proof document
// decoded by the shared strict JSON owner.
const MaxStrictJSONBytes = 1 << 20

// DecodeStrictJSON accepts exactly one bounded UTF-8 JSON object with no
// duplicate or case-ambiguous keys, unknown fields or trailing values. It is
// the single strict decoder shared by the recorder/evidence verifier and the
// Windows lifecycle CLI so proof validation cannot disagree with the
// controller about ambiguous documents.
func DecodeStrictJSON(raw []byte, dst any) error {
	return DecodeStrictJSONLimit(raw, MaxStrictJSONBytes, dst)
}

// DecodeStrictJSONLimit is DecodeStrictJSON with an explicit byte limit.
func DecodeStrictJSONLimit(raw []byte, limit int, dst any) error {
	if len(raw) == 0 || len(raw) > limit {
		return fmt.Errorf("JSON document is empty or exceeds %d bytes", limit)
	}
	if _, err := jsondocument.ParseObject(raw, limit); err != nil {
		return fmt.Errorf("strict JSON: %w", err)
	}
	if err := rejectAmbiguousKeys(raw); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("JSON document contains trailing data")
	}
	return nil
}

// rejectAmbiguousKeys refuses object keys that differ only by ASCII case.
// encoding/json matches struct fields case-insensitively, so both keys could
// populate the same required field with different values.
func rejectAmbiguousKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := walkKeys(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("JSON document contains trailing data")
	}
	return nil
}

func walkKeys(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("strict JSON: %w", err)
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]string{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return fmt.Errorf("strict JSON: %w", err)
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("strict JSON: invalid object key")
			}
			folded := strings.ToLower(key)
			if previous, exists := seen[folded]; exists {
				if previous == key {
					return fmt.Errorf("strict JSON: duplicate JSON field %q", key)
				}
				return fmt.Errorf("strict JSON: ambiguous JSON fields %q and %q", previous, key)
			}
			seen[folded] = key
			if err := walkKeys(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return fmt.Errorf("strict JSON: invalid object")
		}
		return nil
	case '[':
		for decoder.More() {
			if err := walkKeys(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return fmt.Errorf("strict JSON: invalid array")
		}
		return nil
	default:
		return fmt.Errorf("strict JSON: unexpected delimiter")
	}
}
