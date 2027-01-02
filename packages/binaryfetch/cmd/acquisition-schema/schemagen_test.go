package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
)

func TestGeneratedSchemaMatchesCommitted(t *testing.T) {
	if err := ValidateAcquisitionSchema(filepath.Join("..", "..", "..", "..")); err != nil {
		t.Fatal(err)
	}
	data, err := RenderAcquisitionSchema()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"tar.xz"`) {
		t.Fatal("generated schema omits tar.xz")
	}
}

func TestGeneratedSchemaDetectsTampering(t *testing.T) {
	root := t.TempDir()
	if err := SyncAcquisitionSchema(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(AcquisitionSchemaPath))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), `"title": "Declared artifact acquisition"`, `"title": "tampered"`, 1))
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateAcquisitionSchema(root); err == nil || !strings.Contains(err.Error(), "acquisition schema is stale") {
		t.Fatalf("tampered schema accepted: %v", err)
	}
}

// A field added to the Go contract and forgotten here would be refused by every
// schema check of the manifests that use it.
func TestSchemaNamesEveryFieldOfTheContract(t *testing.T) {
	at := func(node any, path ...string) map[string]any {
		for _, key := range path {
			node = node.(map[string]any)[key]
		}
		return node.(map[string]any)
	}
	target := at(AcquisitionSchema(), "properties", "targets", "items", "properties")
	step := at(target, "compose", "items", "properties")
	for contract, properties := range map[reflect.Type]map[string]any{
		reflect.TypeFor[binaryfetch.Target]():        target,
		reflect.TypeFor[binaryfetch.ComposeStep]():   step,
		reflect.TypeFor[binaryfetch.WheelArtifact](): at(step, "wheels", "items", "properties"),
	} {
		for _, field := range reflect.VisibleFields(contract) {
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			if _, ok := properties[name]; !ok {
				t.Errorf("%s.%s (%q) is missing from the schema", contract.Name(), field.Name, name)
			}
		}
	}
}
