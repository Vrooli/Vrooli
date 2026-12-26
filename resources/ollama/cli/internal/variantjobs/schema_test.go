package variantjobs

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestManifestSchemaMatchesVersionedContract(t *testing.T) {
	data, err := os.ReadFile("manifest.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		ID         string                     `json:"$id"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
		Defs       map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("decode owner manifest schema: %v", err)
	}
	var schemaMarker struct {
		Const string `json:"const"`
	}
	if err := json.Unmarshal(schema.Properties["schema"], &schemaMarker); err != nil {
		t.Fatal(err)
	}
	if schema.ID == "" || schemaMarker.Const != ManifestSchema {
		t.Fatalf("manifest schema identity=%q schema-const=%q", schema.ID, schemaMarker.Const)
	}
	assertSchemaFields(t, "record", reflect.TypeOf(Record{}), schema.Properties, schema.Required)
	for name, typ := range map[string]reflect.Type{
		"file": reflect.TypeOf(FilePin{}), "artifact": reflect.TypeOf(ArtifactPin{}), "bundle": reflect.TypeOf(BundlePin{}),
		"dataset": reflect.TypeOf(DatasetPin{}), "tool": reflect.TypeOf(ToolPin{}), "step": reflect.TypeOf(Step{}),
		"evaluationPin": reflect.TypeOf(EvaluationPin{}), "runtime": reflect.TypeOf(RuntimePin{}), "diskPath": reflect.TypeOf(DiskPath{}),
		"distillation": reflect.TypeOf(DistillationGate{}), "plan": reflect.TypeOf(Plan{}), "adapterBinding": reflect.TypeOf(AdapterBinding{}),
		"stepResult": reflect.TypeOf(StepResult{}), "publication": reflect.TypeOf(PublicationReceipt{}),
		"evaluationResult": reflect.TypeOf(EvaluationResult{}), "event": reflect.TypeOf(Event{}),
	} {
		def, ok := schema.Defs[name]
		if !ok {
			t.Fatalf("manifest schema is missing $defs/%s", name)
		}
		assertSchemaFields(t, "$defs/"+name, typ, def.Properties, def.Required)
	}
}

func assertSchemaFields(t *testing.T, name string, typ reflect.Type, properties map[string]json.RawMessage, requiredFields []string) {
	t.Helper()
	required := make(map[string]bool, len(requiredFields))
	for _, field := range requiredFields {
		required[field] = true
	}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		jsonName, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		if jsonName == "-" || jsonName == "" {
			continue
		}
		if _, ok := properties[jsonName]; !ok {
			t.Errorf("%s is missing Go field %s", name, jsonName)
		}
		if options == "" || !strings.Contains(options, "omitempty") {
			if !required[jsonName] {
				t.Errorf("%s does not require non-optional Go field %s", name, jsonName)
			}
		}
	}
}
