package componenttests

import (
	"encoding/json"
	"strings"
	"testing"
)

// A clean axe run (zero violations) must persist an explicit empty list:
// the accessibility gate reads a missing list as "not measured".
func TestCleanAxeRunPersistsAnExplicitEmptyViolationList(t *testing.T) {
	var decoded StoryAxeResults
	if err := json.Unmarshal([]byte(`{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[]}`), &decoded); err != nil {
		t.Fatal(err)
	}
	if err := validateStoryAxeResults(&decoded); err != nil {
		t.Fatalf("clean run rejected: %v", err)
	}
	encoded, err := json.Marshal(componentAccessibility{Schema: "bas-accessibility-snapshot/v1", Snapshot: "- main", Axe: &decoded})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"violations":[]`) {
		t.Fatalf("persisted accessibility evidence dropped the empty violation list: %s", encoded)
	}
}
