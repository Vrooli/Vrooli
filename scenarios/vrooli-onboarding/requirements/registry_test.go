package requirements

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A requirement that names a test that is gone claims what nobody can check.
func TestValidationEntriesHaveEvidence(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("*", "module.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no requirement modules found")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var module struct {
			Requirements []struct {
				ID         string `json:"id"`
				Validation []struct {
					Status string `json:"status"`
					Ref    string `json:"ref"`
					Notes  string `json:"notes"`
				} `json:"validation"`
			} `json:"requirements"`
		}
		if err := json.Unmarshal(data, &module); err != nil {
			t.Fatalf("decode %s: %v", file, err)
		}
		for _, requirement := range module.Requirements {
			for _, validation := range requirement.Validation {
				if strings.TrimSpace(validation.Ref) == "" {
					t.Errorf("%s/%s has no evidence ref", file, requirement.ID)
				} else if _, err := os.Stat(filepath.Join("..", validation.Ref)); err != nil {
					t.Errorf("%s/%s names a test that is not there: %s", file, requirement.ID, validation.Ref)
				}
			}
		}
	}
}
