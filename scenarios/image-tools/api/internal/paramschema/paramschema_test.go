package paramschema

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func mustCompile(t *testing.T, raw string) *Schema {
	t.Helper()
	s, err := Compile([]byte(raw))
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return s
}

const objectRemovalSchema = `{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "grow_px": {"type": "integer", "minimum": 0, "maximum": 64},
    "halo_threshold": {"type": "integer", "minimum": 0, "maximum": 255},
    "mode": {"type": "string", "enum": ["soft", "hard"]},
    "feather": {"type": "boolean"}
  }
}`

func TestValidateAcceptsValidValues(t *testing.T) {
	s := mustCompile(t, objectRemovalSchema)
	if err := s.Validate(map[string]any{"grow_px": float64(12), "mode": "soft", "feather": true}); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
}

func TestValidateRejectsUnknownKey(t *testing.T) {
	s := mustCompile(t, objectRemovalSchema)
	err := s.Validate(map[string]any{"nope": float64(1)})
	if err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Fatalf("expected unknown-parameter error, got %v", err)
	}
}

func TestValidateRejectsNonInteger(t *testing.T) {
	s := mustCompile(t, objectRemovalSchema)
	err := s.Validate(map[string]any{"grow_px": 1.5})
	if err == nil || !strings.Contains(err.Error(), "integer") {
		t.Fatalf("expected integer error, got %v", err)
	}
}

func TestValidateRejectsOutOfRange(t *testing.T) {
	s := mustCompile(t, objectRemovalSchema)
	if err := s.Validate(map[string]any{"grow_px": float64(65)}); err == nil {
		t.Fatal("expected maximum violation")
	}
	if err := s.Validate(map[string]any{"grow_px": float64(-1)}); err == nil {
		t.Fatal("expected minimum violation")
	}
}

func TestValidateRejectsWrongType(t *testing.T) {
	s := mustCompile(t, objectRemovalSchema)
	if err := s.Validate(map[string]any{"grow_px": "12"}); err == nil {
		t.Fatal("expected type error for string-integer")
	}
	if err := s.Validate(map[string]any{"feather": "yes"}); err == nil {
		t.Fatal("expected type error for string-boolean")
	}
}

func TestValidateEnum(t *testing.T) {
	s := mustCompile(t, objectRemovalSchema)
	if err := s.Validate(map[string]any{"mode": "medium"}); err == nil {
		t.Fatal("expected enum violation")
	}
}

func TestValidateRequired(t *testing.T) {
	s := mustCompile(t, `{"type":"object","required":["x"],"properties":{"x":{"type":"number"}}}`)
	err := s.Validate(map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("expected required error, got %v", err)
	}
}

func TestValidateNestedObjectAndArray(t *testing.T) {
	s := mustCompile(t, `{
	  "type":"object",
	  "properties":{
	    "roi":{"type":"object","additionalProperties":false,"properties":{"x":{"type":"number","minimum":0}}},
	    "boxes":{"type":"array","items":{"type":"object","properties":{"w":{"type":"number","maximum":1}}}}
	  }
	}`)
	if err := s.Validate(map[string]any{
		"roi":   map[string]any{"x": 0.5},
		"boxes": []any{map[string]any{"w": 0.9}},
	}); err != nil {
		t.Fatalf("expected valid nested value, got %v", err)
	}
	err := s.Validate(map[string]any{"roi": map[string]any{"x": float64(-1)}})
	if err == nil {
		t.Fatal("expected nested minimum violation")
	}
	err = s.Validate(map[string]any{"boxes": []any{map[string]any{"w": 2.0}}})
	if err == nil {
		t.Fatal("expected array item maximum violation")
	}
}

func TestCompileRejectsUnsupportedSchema(t *testing.T) {
	cases := []string{
		``,
		`{`,
		`{"type":"null"}`,
		`{"type":"object","properties":"nope"}`,
		`{"type":"object","additionalProperties":"nope"}`,
	}
	for _, raw := range cases {
		if _, err := Compile([]byte(raw)); err == nil {
			t.Errorf("Compile(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestValidateRequiresTrue(t *testing.T) {
	s := mustCompile(t, `{
	  "type":"object",
	  "properties":{
	    "crop_to_mask":{"type":"boolean"},
	    "context_pixels":{"type":"integer","minimum":0,"maximum":512}
	  },
	  "requiresTrue":{"context_pixels":["crop_to_mask"]}
	}`)
	if err := s.Validate(map[string]any{"crop_to_mask": true, "context_pixels": float64(32)}); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
	if err := s.Validate(map[string]any{"context_pixels": float64(32)}); err == nil {
		t.Fatal("expected missing crop_to_mask to fail")
	}
	if err := s.Validate(map[string]any{"crop_to_mask": false, "context_pixels": float64(32)}); err == nil {
		t.Fatal("expected crop_to_mask=false to fail")
	}
	if err := s.Validate(map[string]any{"crop_to_mask": false}); err != nil {
		t.Fatalf("crop_to_mask alone should be valid, got %v", err)
	}
}

func TestValidateMaxItems(t *testing.T) {
	s := mustCompile(t, `{"type":"object","properties":{"xs":{"type":"array","maxItems":2,"items":{"type":"number"}}}}`)
	if err := s.Validate(map[string]any{"xs": []any{float64(1), float64(2)}}); err != nil {
		t.Fatalf("two items should pass: %v", err)
	}
	if err := s.Validate(map[string]any{"xs": []any{float64(1), float64(2), float64(3)}}); err == nil {
		t.Fatal("three items should fail maxItems")
	}
}

func TestValidateStringLength(t *testing.T) {
	s := mustCompile(t, `{"type":"object","properties":{"text":{"type":"string","minLength":1,"maxLength":5}}}`)
	for _, ok := range []string{"a", "abcde", "héllo"} {
		if err := s.Validate(map[string]any{"text": ok}); err != nil {
			t.Errorf("%q should pass: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "abcdef"} {
		if err := s.Validate(map[string]any{"text": bad}); err == nil {
			t.Errorf("%q should fail the length bounds", bad)
		}
	}
	if _, err := Compile([]byte(`{"type":"object","properties":{"text":{"type":"string","minLength":-1}}}`)); err == nil {
		t.Error("a negative minLength should not compile")
	}
}

func TestCompileRejectsMistypedOrMissingConstraints(t *testing.T) {
	for _, part := range []string{
		`"properties":{"x":null}`,
		`"properties":{"x":{"type":"string","patern":"[a-z]"}}`,
		`"properties":{"x":{"type":"string","pattern":"["}}`,
		`"properties":{"x":{"type":"string","maxLength":0,"minLength":1}}`,
		`"properties":{"x":{"type":"array","maxItems":-1,"items":{"type":"number"}}}`,
		`"properties":{"x":{"type":"array"}}`,
		`"properties":{"x":{"type":"integer","minimum":"0"}}`,
		`"properties":{"x":{"type":"number","minimum":10,"maximum":9}}`,
		`"required":["missing"]`,
		`"requiresTrue":{"x":["not_a_flag"]},"properties":{"x":{"type":"number"},"not_a_flag":{"type":"string"}}`,
		`"withinFrame":false`,
	} {
		if _, err := Compile([]byte(`{"type":"object",` + part + `}`)); err == nil {
			t.Errorf("invalid contract accepted: %s", part)
		}
	}
}

func TestValidatePatternsAndFiniteNumbers(t *testing.T) {
	s := mustCompile(t, `{"type":"object","properties":{"grid":{"type":"string","pattern":"^[0-9]{1,2}[xX][0-9]{1,2}$"},"scale":{"type":"number"}}}`)
	if err := s.Validate(map[string]any{"grid": "10X2", "scale": 0.0}); err != nil {
		t.Fatal(err)
	}
	for _, values := range []map[string]any{{"grid": "2 by 4"}, {"scale": math.NaN()}, {"scale": math.Inf(1)}} {
		if s.Validate(values) == nil {
			t.Errorf("invalid parameters accepted: %v", values)
		}
	}
}

func TestValidateFrameAtNestedIndex(t *testing.T) {
	s := mustCompile(t, `{"type":"object","properties":{"boxes":{"type":"array","items":{"type":"object","withinFrame":true}}}}`)
	box := map[string]any{"x": 0.5, "width": 0.5, "y": 0.0, "height": 1.0}
	if err := s.Validate(map[string]any{"boxes": []any{box}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"x": 0.5, "width": 0.51, "y": 0.0, "height": 1.0}, map[string]any{"x": 0.5, "width": 0.5, "y": 0.1, "height": 0.0}} {
		if err := s.Validate(map[string]any{"boxes": []any{box, bad}}); err == nil || !strings.Contains(err.Error(), "boxes[1]") {
			t.Errorf("expected qualified error for %v, got %v", bad, err)
		}
	}
}

func TestReadOnlySchemaViewsAreIndependentOfTheValidator(t *testing.T) {
	s := mustCompile(t, `{"type":"object","properties":{"mode":{"type":"array","items":{"type":"string","enum":["all","one"]}},"flag":{"type":"boolean"},"size":{"type":"integer","enum":[1,2]}},"required":["flag"],"requiresTrue":{"mode":["flag"]}}`)
	mode := s.Property("mode")
	if s.Kind() != "object" || !s.Required("flag") || s.Required("mode") || mode.Items().Kind() != "string" || s.Property("missing") != nil || s.Items() != nil || s.Property("size").Choices() != nil {
		t.Fatal("schema view disagrees with declared fields")
	}
	names, choices, switches := s.Names(), mode.Choices(), s.RequiresTrue("mode")
	if !slices.Equal(names, []string{"flag", "mode", "size"}) || !slices.Equal(choices, []string{"all", "one"}) || !slices.Equal(switches, []string{"flag"}) {
		t.Fatalf("unexpected projection %v %v %v", names, choices, switches)
	}
	names[0], choices[0], switches[0] = "other", "other", "other"
	if s.Names()[0] != "flag" || mode.Choices()[0] != "all" || s.RequiresTrue("mode")[0] != "flag" {
		t.Error("a projection changed the shared contract")
	}
	if err := s.Validate(map[string]any{"flag": true, "mode": []any{"all"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(map[string]any{"flag": true, "mode": "all"}); err == nil {
		t.Fatal("expected an array")
	}
}

func TestInvalidNestedTypeAndDependency(t *testing.T) {
	for _, raw := range []string{
		`{"type":"object","properties":{"text":{"type":"missing"}}}`,
		`{"type":"object","properties":{"text":{"type":"string"}},"requiresTrue":{"text":[]}}`,
	} {
		if _, err := Compile([]byte(raw)); err == nil {
			t.Fatalf("accepted bad schema %s", raw)
		}
	}
	s := mustCompile(t, `{"type":"object","properties":{"text":{"type":"string"}}}`)
	if s.Validate(map[string]any{"text": true}) == nil {
		t.Fatal("accepted a boolean as a string")
	}
	if s.Property("missing").Choices() != nil {
		t.Fatal("undeclared field must not offer choices")
	}
}
