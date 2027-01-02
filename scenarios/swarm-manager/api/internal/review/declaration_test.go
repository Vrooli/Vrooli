package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// The Agent Manager declaration reader needs the discriminator to be required
// inside each branch, even when the outer JSON Schema already requires it.
func TestIndependentReviewDeclaresOutcomeInEachAlternative(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", ".vrooli", "agent-manager", "independent-review.json"))
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		OneOf []struct {
			Required   []string
			Properties map[string]struct{ Const string }
		}
	}
	var workflow struct {
		Nodes []struct {
			Run struct{ ResultSpec struct{ Schema result } }
		}
		OutputSchema struct{ Properties struct{ Result result } }
	}
	if err := json.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	output := workflow.OutputSchema.Properties.Result
	if len(workflow.Nodes) != 1 || !reflect.DeepEqual(workflow.Nodes[0].Run.ResultSpec.Schema, output) {
		t.Fatal("independent review and its consumer must use the same outcome alternatives")
	}
	remaining := map[string]bool{"accepted": true, "changes-requested": true, "inconclusive": true}
	for i, branch := range output.OneOf {
		value := branch.Properties["outcome"].Const
		if !remaining[value] || !slices.Contains(branch.Required, "outcome") {
			t.Fatalf("alternative %d must require a distinct outcome constant, got %q", i, value)
		}
		delete(remaining, value)
	}
	if len(remaining) > 0 {
		t.Fatalf("missing outcome alternatives: %v", remaining)
	}
}
