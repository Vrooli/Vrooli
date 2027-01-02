package mcpcatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSchemaPreflight(t *testing.T) {
	s := PublicSession{allowed: map[string][]string{"search": {"limit"}}, Tools: []PublicTool{{Name: "search", InputSchema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":10},"query":{"type":"string","minLength":2}},"additionalProperties":false}`)}}}
	for _, args := range []string{`{"limit":0}`, `{"limit":11}`, `{"limit":1.2}`, `{"limit":"private"}`, `{"limit":1,"private":"secret"}`, `{"limit":1,"query":""}`} {
		_, err := s.Call(t.Context(), "search", json.RawMessage(args))
		if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret") || s.called.Load() || s.outcome.Load() != nil {
			t.Fatal(err)
		}
	}
	if err := s.ValidateInput("search", json.RawMessage(`{"limit":1,"query":"valid"}`)); err != nil {
		t.Fatal(err)
	}
	if !s.CanCall("search") {
		t.Fatal("validation consumed session")
	}
}
func TestNoExternalSchemas(t *testing.T) {
	for _, ref := range []string{"file:///private", "https://example.invalid/private"} {
		err := validateToolSchema([]byte(`{"$ref":"`+ref+`"}`), []byte("{}"))
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
}
