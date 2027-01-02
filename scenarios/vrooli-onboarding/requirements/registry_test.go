package requirements

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readRegistryFile(t *testing.T, file string, value any) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, value); err != nil {
		t.Fatalf("decode %s: %v", file, err)
	}
}

// A link can cross modules. Collect each requirement before checking its links.
func TestValidationEntriesHaveEvidence(t *testing.T) {
	var index struct {
		Imports []string
		Modules []struct {
			Path  string
			Count int      `json:"requirement_count"`
			IDs   []string `json:"requirement_ids"`
		}
	}
	readRegistryFile(t, "index.json", &index)
	files, err := filepath.Glob(filepath.Join("*", "module.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no requirement modules found")
	}
	imports := map[string]bool{}
	for _, file := range index.Imports {
		if imports[file] {
			t.Errorf("duplicate import %s", file)
		}
		imports[file] = true
	}
	owners := map[string]string{}
	links := map[string][]string{}
	for _, file := range files {
		if !imports[filepath.ToSlash(file)] {
			t.Errorf("index.json does not import %s", file)
		}
		delete(imports, filepath.ToSlash(file))
		var module struct {
			Requirements []struct {
				ID         string
				Children   []string
				DependsOn  []string `json:"depends_on"`
				Validation []struct {
					Ref string `json:"ref"`
				} `json:"validation"`
			} `json:"requirements"`
		}
		readRegistryFile(t, file, &module)
		for _, requirement := range module.Requirements {
			if owner, exists := owners[requirement.ID]; exists {
				t.Errorf("%s appears in both %s and %s", requirement.ID, owner, file)
			}
			owners[requirement.ID] = filepath.Dir(file)
			links[requirement.ID] = append(requirement.Children, requirement.DependsOn...)
			if len(requirement.Validation) == 0 {
				t.Errorf("%s/%s has no validation entries", file, requirement.ID)
			}
			for _, validation := range requirement.Validation {
				if strings.TrimSpace(validation.Ref) == "" {
					t.Errorf("%s/%s has no evidence ref", file, requirement.ID)
				} else if _, err := os.Stat(filepath.Join("..", validation.Ref)); err != nil {
					t.Errorf("%s/%s names a test that is not there: %s", file, requirement.ID, validation.Ref)
				}
			}
		}
	}
	for file := range imports {
		t.Errorf("index.json imports missing module %s", file)
	}
	for id, targets := range links {
		for _, target := range targets {
			if owners[target] == "" {
				t.Errorf("%s references missing requirement %s", id, target)
			}
		}
	}
	for _, module := range index.Modules {
		if module.Count != len(module.IDs) {
			t.Errorf("%s declares %d requirements but lists %d", module.Path, module.Count, len(module.IDs))
		}
		for _, id := range module.IDs {
			if owners[id] != module.Path {
				t.Errorf("index.json lists an unknown, misplaced or repeated requirement %s in %s", id, module.Path)
			}
			delete(owners, id)
		}
	}
	for id, owner := range owners {
		t.Errorf("index.json omits %s from %s", id, owner)
	}
}
