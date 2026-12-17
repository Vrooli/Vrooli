package mcpcatalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

// InputDigest uses the same normalized schema fingerprint as tool health.
func (s *PublicSession) InputDigest(name string) (string, error) {
	if s.CanCall(name) {
		for _, tool := range s.Tools {
			if tool.Name == name {
				return inputHash(tool)
			}
		}
	}
	return "", errors.New("tool unavailable or tool list changed, review the current MCP tools")
}

// ValidateInput runs before committing the one-shot request. Neither the
// input nor provider-controlled validator messages may appear in errors.
func (s *PublicSession) ValidateInput(name string, args json.RawMessage) error {
	required, ok := s.allowed[name]
	if !ok {
		return errors.New("tool unavailable or tool list changed, review the current MCP tools")
	}
	var object map[string]json.RawMessage
	if len(args) > MaxPublicInput || json.Unmarshal(args, &object) != nil || object == nil {
		return errors.New("expected one JSON argument object up to 64 KiB")
	}
	for _, field := range required {
		if _, ok := object[field]; !ok {
			if publicArgumentName.MatchString(field) {
				return errors.New("required argument missing from tool input: " + field)
			}
			return errors.New("required argument missing, inspect the tool input schema")
		}
	}

	for _, tool := range s.Tools {
		if tool.Name == name {
			return validateToolSchema(tool.InputSchema, args)
		}
	}
	return errors.New("tool input schema unavailable")
}

func validateToolSchema(schema, args json.RawMessage) error {
	invalid := errors.New("cannot validate the live MCP schema locally. No tool call sent")
	const root = "https://mcp.invalid/input.json"
	c := jsonschema.NewCompiler()
	c.LoadURL = func(string) (io.ReadCloser, error) { return nil, invalid }
	if c.AddResource(root, bytes.NewReader(schema)) != nil {
		return invalid
	}
	compiled, err := c.Compile(root)
	if err != nil {
		return invalid
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	var obj map[string]any
	if dec.Decode(&obj) != nil || obj == nil {
		return errors.New("invalid argument object")
	}
	if err := compiled.Validate(obj); err != nil {
		var v *jsonschema.ValidationError
		if errors.As(err, &v) {
			for len(v.Causes) == 1 {
				v = v.Causes[0]
			}
			field := strings.SplitN(strings.TrimPrefix(v.InstanceLocation, "/"), "/", 2)[0]
			if publicArgumentName.MatchString(field) && compiled.Properties[field] != nil {
				return errors.New("argument does not match the live input schema: " + field)
			}
		}
		return errors.New("arguments do not match the live input schema")
	}
	return nil
}
