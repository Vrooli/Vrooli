// Package postgres contains PostgreSQL value adapters used with api-core's
// database pools. It owns no connections and keeps provider-specific wire
// formats out of transport handlers.
package postgres

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

type StringArray []string

type arrayValue struct{ value any }

func Array(value any) driver.Valuer { return arrayValue{value: value} }

func (a arrayValue) Value() (driver.Value, error) {
	v, ok := indirectValue(reflect.ValueOf(a.value))
	if !ok {
		return "{}", nil
	}
	if v.Kind() != reflect.Slice && v.Kind() != reflect.Array {
		return nil, fmt.Errorf("postgres array value must be a slice or array")
	}
	items := make([]string, v.Len())
	for i := 0; i < v.Len(); i++ {
		items[i] = encodeArrayElement(v.Index(i))
	}
	return "{" + strings.Join(items, ",") + "}", nil
}

func indirectValue(value reflect.Value) (reflect.Value, bool) {
	if !value.IsValid() {
		return reflect.Value{}, false
	}
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return reflect.Value{}, false
		}
		value = value.Elem()
	}
	return value, true
}

func encodeArrayElement(value reflect.Value) string {
	item, ok := indirectValue(value)
	if !ok {
		return "NULL"
	}
	text := fmt.Sprint(item.Interface())
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}

func (a *StringArray) Scan(src any) error {
	if src == nil {
		*a = nil
		return nil
	}
	raw, err := arraySource(src)
	if err != nil {
		return err
	}
	values, err := parseStringArray(raw)
	if err != nil {
		return err
	}
	*a = StringArray(values)
	return nil
}

func arraySource(src any) (string, error) {
	switch value := src.(type) {
	case string:
		return value, nil
	case []byte:
		return string(value), nil
	default:
		return "", fmt.Errorf("cannot scan PostgreSQL array from %T", src)
	}
}

func parseStringArray(raw string) ([]string, error) {
	if len(raw) < 2 || raw[0] != '{' || raw[len(raw)-1] != '}' {
		return nil, errors.New("invalid PostgreSQL array")
	}
	if raw == "{}" {
		return []string{}, nil
	}
	var out []string
	parser := arrayItemParser{}
	for _, r := range raw[1 : len(raw)-1] {
		if parser.consume(r) {
			out = append(out, parser.value())
			parser.reset()
		}
	}
	if parser.quoted || parser.escaped {
		return nil, errors.New("unterminated PostgreSQL array element")
	}
	return append(out, parser.value()), nil
}

type arrayItemParser struct {
	text      strings.Builder
	quoted    bool
	escaped   bool
	wasQuoted bool
}

func (p *arrayItemParser) consume(r rune) bool {
	if p.escaped {
		p.text.WriteRune(r)
		p.escaped = false
		return false
	}
	if p.quoted && r == '\\' {
		p.escaped = true
		return false
	}
	if r == '"' {
		p.quoted = !p.quoted
		p.wasQuoted = true
		return false
	}
	if r == ',' && !p.quoted {
		return true
	}
	p.text.WriteRune(r)
	return false
}

func (p *arrayItemParser) value() string {
	value := p.text.String()
	if !p.wasQuoted && value == "NULL" {
		return ""
	}
	return value
}

func (p *arrayItemParser) reset() {
	p.text.Reset()
	p.wasQuoted = false
}

func QuoteIdentifier(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }

// SQLStateError is implemented by PostgreSQL drivers for server-side errors.
type SQLStateError interface {
	SQLState() string
}
