package verification

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

const MaxInputBytes = 8192

var errInvalid = errors.New("provide a single website check with distinct supported fields and nonempty values")

// ParseInput keeps checkout, direct HTTP and the worker on the same request.
// encoding/json's default struct matching folds case, accepts null strings and
// merges duplicate objects. Those aliases are unsafe for idempotency binding.
func ParseInput(raw []byte) (Input, error) {
	if len(raw) > MaxInputBytes || !utf8.Valid(raw) {
		return Input{}, errInvalid
	}
	var in Input
	d := json.NewDecoder(bytes.NewReader(raw))
	err := readObject(d, func(field string) error {
		switch field {
		case "url":
			return readText(d, &in.URL)
		case "profile":
			return readText(d, &in.Profile)
		case "expect_text":
			return readText(d, &in.ExpectText)
		case "interaction":
			in.Interaction = &Interaction{}
			return readObject(d, func(key string) error {
				switch key {
				case "click":
					return readText(d, &in.Interaction.Click)
				case "expect_text":
					return readText(d, &in.Interaction.ExpectText)
				default:
					return errInvalid
				}
			})
		default:
			return errInvalid
		}
	})
	if err != nil || d.Decode(new(any)) != io.EOF {
		return Input{}, errInvalid
	}
	return in, in.Validate()
}

func readObject(d *json.Decoder, field func(string) error) error {
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return errInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] || field(name) != nil {
			return errInvalid
		}
		seen[name] = true
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return errInvalid
	}
	return nil
}

func readText(d *json.Decoder, dst *string) error {
	if d.Decode(dst) != nil || *dst == "" {
		return errInvalid
	}
	return nil
}
