package portability

import (
	"strings"
	"testing"
)

// [REQ:PORT-003]
func TestLegacyRecipeShapesPreserveTheSameDraft(t *testing.T) {
	const recipe = `{"id":"old-soup","name":"Old soup","reviewed":false,"servings":2.500}`
	for _, content := range []string{recipe, "[" + recipe + "]", `{"recipes":[` + recipe + "]}", `{"schemaVersion":1,"profile":{},"recipes":[` + recipe + `],"plan":[null,null,null,null,null,null,null],"completed":[],"checked":[]}`} {
		value, err := ImportLegacy([]byte(content))
		if err != nil {
			t.Fatal(err)
		}
		if len(value.Recipes) != 1 || value.Recipes[0].CanonicalYield != "2.5" || value.Assertions[0].Reviewed == nil || *value.Assertions[0].Reviewed {
			t.Fatalf("legacy shape lost its draft or false review flag: %+v", value)
		}
	}
}

func TestLegacyImportRejectsUnidentifiedWorkspacesAndInvalidGraphs(t *testing.T) {
	for _, test := range []struct{ content, errorPart string }{
		{`{"schemaVersion":1,"recipes":[]}`, "requires profile"},
		{`{"format":"daily.recipes","schemaVersion":2,"recipes":[]}`, "named formats"},
		{`{"id":"r","name":"Rice","steps":[{"id":"cook","inputs":["missing"]}]}`, "dangling component reference"},
		{`{"id":"r","name":"Rice","steps":[{"id":"a","after":["b"]},{"id":"b","after":["a"]}]}`, "cycle detected"},
		{`{"id":"r","name":"Rice","servings":"2"}`, "must be a JSON number or null"},
		{`{"id":"r","name":"Rice","servings":1e1000000}`, "decimal exponent exceeds"},
	} {
		_, err := ImportLegacy([]byte(test.content))
		if err == nil || !strings.Contains(err.Error(), test.errorPart) {
			t.Errorf("ImportLegacy(%s) = %v, want %q", test.content, err, test.errorPart)
		}
	}
}
