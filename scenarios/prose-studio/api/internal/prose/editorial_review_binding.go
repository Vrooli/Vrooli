package prose

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ledgerBinding reproduces the digest computed by scripts/review_ledger.py.
// The helper hashes json.dumps(subject, sort_keys=True), which uses Python's
// default separators and ASCII escaping. Keeping this exact format lets the
// desk reject forged or stale ledger bindings without trusting the field.
func ledgerBinding(owner string, copy ReviewCopy) (string, error) {
	flags, err := decodeLedgerArray(copy.Flags)
	if err != nil {
		return "", err
	}
	dismissals, err := decodeLedgerArray(copy.Dismissals)
	if err != nil {
		return "", err
	}
	subject := []any{owner, copy.ID, copy.Version, copy.ManifestSHA256, copy.SHA256, flags, dismissals}
	encoded, err := pythonJSON(subject)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(encoded))
	return hex.EncodeToString(sum[:]), nil
}

func decodeLedgerArray(raw json.RawMessage) ([]any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, errors.New("the ledger state is incomplete")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	items, ok := value.([]any)
	if !ok {
		return nil, errors.New("the ledger state is invalid")
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, errors.New("the ledger state is invalid")
		}
	}
	return items, nil
}

func pythonJSON(value any) (string, error) {
	var out strings.Builder
	if err := writePythonValue(&out, value); err != nil {
		return "", err
	}
	return out.String(), nil
}

func writePythonValue(out *strings.Builder, value any) error {
	switch item := value.(type) {
	case nil:
		out.WriteString("null")
	case bool:
		if item {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case string:
		writePythonString(out, item)
	case json.Number:
		writePythonNumber(out, item)
	case []any:
		return writePythonArray(out, item)
	case map[string]any:
		return writePythonObject(out, item)
	default:
		return fmt.Errorf("unsupported ledger value %T", value)
	}
	return nil
}

func writePythonArray(out *strings.Builder, items []any) error {
	out.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			out.WriteString(", ")
		}
		if err := writePythonValue(out, item); err != nil {
			return err
		}
	}
	out.WriteByte(']')
	return nil
}

func writePythonObject(out *strings.Builder, item map[string]any) error {
	keys := make([]string, 0, len(item))
	for key := range item {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			out.WriteString(", ")
		}
		writePythonString(out, key)
		out.WriteString(": ")
		if err := writePythonValue(out, item[key]); err != nil {
			return err
		}
	}
	out.WriteByte('}')
	return nil
}

func writePythonNumber(out *strings.Builder, value json.Number) {
	text := value.String()
	if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
		out.WriteString(strconv.FormatInt(integer, 10))
		return
	}
	out.WriteString(text)
}

func writePythonString(out *strings.Builder, value string) {
	out.WriteByte('"')
	for _, char := range value {
		writePythonRune(out, char)
	}
	out.WriteByte('"')
}

func writePythonRune(out *strings.Builder, char rune) {
	switch char {
	case '"':
		out.WriteString(`\"`)
	case '\\':
		out.WriteString(`\\`)
	case '\b':
		out.WriteString(`\b`)
	case '\f':
		out.WriteString(`\f`)
	case '\n':
		out.WriteString(`\n`)
	case '\r':
		out.WriteString(`\r`)
	case '\t':
		out.WriteString(`\t`)
	default:
		writePythonControl(out, char)
	}
}

func writePythonControl(out *strings.Builder, char rune) {
	if char < 0x20 || (char >= 0x7f && char <= 0xffff) {
		fmt.Fprintf(out, `\u%04x`, char)
		return
	}
	if char > 0xffff {
		offset := char - 0x10000
		fmt.Fprintf(out, `\u%04x\u%04x`, 0xd800+(offset>>10), 0xdc00+(offset&0x3ff))
		return
	}
	out.WriteRune(char)
}
