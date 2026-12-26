package workflows

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const orderedNodes = `"nodes":[{"id":"start","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"https://example.test/"}}},{"id":"wait","action":{"type":"ACTION_TYPE_WAIT","wait":{}}},{"id":"verify","action":{"type":"ACTION_TYPE_ASSERT","assert":{}}}]`

func TestOnlyOmittedEdgesSequenceSimpleAuthoredNodes(t *testing.T) {
	for _, source := range []string{"{" + orderedNodes + "}", `{"flowDefinition":{` + orderedNodes + `}}`} {
		document, err := ResolveDocumentJSON([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		def, err := DecodeDefinition(document.Definition)
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := document.Definition["edges"]; exists {
			t.Fatal("mutated source")
		}
		if edges := def.GetEdges(); len(edges) != 2 || edges[0].Source != "start" || edges[0].Target != "wait" || edges[1].Source != "wait" || edges[1].Target != "verify" {
			t.Fatalf("ordered edges = %v", edges)
		}
		raw, err := protojson.Marshal(def)
		if err != nil {
			t.Fatal(err)
		}
		next, err := DecodeDefinitionJSON(raw)
		if err != nil || !proto.Equal(def, next) {
			t.Fatalf("round trip: %v, %v", next, err)
		}
	}
	var nodes []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(orderedNodes, `"nodes":`)), &nodes); err != nil {
		t.Fatal(err)
	}
	if def, err := DecodeDefinition(map[string]any{"nodes": nodes}); err != nil || len(def.GetEdges()) != 2 {
		t.Fatalf("typed map input = %v, %v", def, err)
	}
}

func TestGraphRejectsPartialOrAmbiguousTopology(t *testing.T) {
	for name, source := range map[string]string{
		"empty":             orderedNodes + `,"edges":[]`,
		"null":              orderedNodes + `,"edges":null`,
		"duplicate node":    strings.Replace(orderedNodes, "verify", "wait", 1),
		"empty node":        strings.Replace(orderedNodes, "verify", " ", 1),
		"partial":           orderedNodes + `,"edges":[{"source":"start","target":"wait"}]`,
		"unknown":           orderedNodes + `,"edges":[{"source":"start","target":"missing"}]`,
		"duplicate id":      orderedNodes + `,"edges":[{"id":"e","source":"start","target":"wait"},{"id":"e","source":"wait","target":"verify"}]`,
		"ambiguous":         orderedNodes + `,"edges":[{"source":"start","target":"wait"},{"source":"start","target":"verify","label":"pass"}]`,
		"duplicate edge":    orderedNodes + `,"edges":[{"source":"start","target":"wait"},{"source":"start","target":"wait"},{"source":"wait","target":"verify"}]`,
		"cycle":             orderedNodes + `,"edges":[{"source":"start","target":"wait"},{"source":"wait","target":"verify"},{"source":"verify","target":"start"}]`,
		"unreachable cycle": orderedNodes + `,"edges":[{"source":"wait","target":"verify"},{"source":"verify","target":"wait"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeDefinitionJSON([]byte("{" + source + "}")); err == nil {
				t.Fatal("accepted invalid topology")
			}
		})
	}
	for _, kind := range []string{`"ACTION_TYPE_LOOP"`, `"ACTION_TYPE_CONDITIONAL"`, "27", "28", "0"} {
		source := fmt.Sprintf(`{"nodes":[{"id":"start","action":{"type":%s}},{"id":"verify","action":{"type":"ACTION_TYPE_ASSERT","assert":{}}}]}`, kind)
		if _, err := DecodeDefinitionJSON([]byte(source)); err == nil {
			t.Fatalf("implicit sequence accepted for %s", kind)
		}
	}
}

func TestGraphRespectsExplicitEntryAndBranches(t *testing.T) {
	for _, source := range []string{
		"{" + orderedNodes + `,"edges":[{"source":"wait","target":"start"},{"source":"start","target":"verify"}]}`,
		"{" + orderedNodes + `,"edges":[{"source":"start","target":"wait"},{"source":"start","target":"verify","label":"error"}]}`,
		`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_CONDITIONAL"}},{"id":"yes"},{"id":"no"}],"edges":[{"source":"a","target":"yes","label":"true"},{"source":"a","target":"no","label":"false"}]}`,
		`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_LOOP"}},{"id":"body"},{"id":"after"}],"edges":[{"source":"a","target":"body","sourceHandle":"loopbody"},{"source":"body","target":"a","targetHandle":"loopContinue"},{"source":"a","target":"after"}]}`,
	} {
		if _, err := DecodeDefinitionJSON([]byte(source)); err != nil {
			t.Errorf("valid graph: %v", err)
		}
	}
}
