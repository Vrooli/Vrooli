package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEveryManagedServiceSaysWhatItIsForInPlainWords(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "..", "resources", "*", "resource.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no manifests found: %v", err)
	}
	names := map[string]string{}
	for _, path := range paths {
		m, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, issue := range EngineWordIssues(m) {
			t.Errorf("%s: %s", m.Name, issue)
		}
		if m.Driver != DriverManagedService {
			continue
		}
		if other, taken := names[m.PlainName]; taken {
			t.Errorf("%s and %s are both called %q; a person could not tell them apart", m.Name, other, m.PlainName)
		}
		names[m.PlainName] = m.Name
	}
}

func TestJobListInTheSchemaIsTheOneInCode(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(SchemaPath)))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			Job struct {
				Enum []EngineJob `json:"enum"`
			} `json:"job"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Properties.Job.Enum, EngineJobs()) {
		t.Fatalf("schema jobs = %v, code jobs = %v", schema.Properties.Job.Enum, EngineJobs())
	}
}

func TestEngineWordsAreChecked(t *testing.T) {
	service := ResourceManifest{Name: "demo", Driver: DriverManagedService, Ports: []ResourcePort{{Name: "http"}}}
	if issues := EngineWordIssues(service); len(issues) != 2 {
		t.Fatalf("a service without words has issues %v, want its job and its plain name", issues)
	}
	if issues := EngineWordIssues(ResourceManifest{Name: "tool", Driver: DriverExternalCLI}); issues != nil {
		t.Fatalf("a tool is not an engine, yet got %v", issues)
	}
	service.Job = "cook"
	if err := validateEngineWords(service); err == nil || !strings.Contains(err.Error(), "cook") {
		t.Fatalf("unknown job accepted: %v", err)
	}
	service.Job, service.SleepsWhenUnused = EngineJobThink, true
	if err := validateEngineWords(service); err != nil {
		t.Fatal(err)
	}
	service.Ports = nil
	if err := validateEngineWords(service); err == nil {
		t.Fatal("a service without ports cannot show that nobody is connected, yet it may sleep")
	}
}
