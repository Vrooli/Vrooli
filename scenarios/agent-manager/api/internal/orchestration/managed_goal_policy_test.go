package orchestration

import "testing"

// The goal-loop requirement for a managed OpenCode research dispatch is
// configurable but OFF by default: the operator's policy is that the loop's
// presence must not block a managed launch on its own.
func TestManagedOpenCodeGoalLoopRequirementIsOffByDefault(t *testing.T) {
	t.Setenv(managedOpenCodeGoalLoopRequiredEnv, "")
	if managedOpenCodeGoalLoopRequired() {
		t.Fatal("the managed-OpenCode goal-loop requirement must be off by default")
	}
}

func TestManagedOpenCodeGoalLoopRequirementParsesSwitch(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"", false}, {"0", false}, {"false", false}, {"no", false}, {"off", false}, {"disabled", false},
		{"1", true}, {"true", true}, {"on", true}, {" YES ", true},
	} {
		t.Setenv(managedOpenCodeGoalLoopRequiredEnv, tc.value)
		if got := managedOpenCodeGoalLoopRequired(); got != tc.want {
			t.Fatalf("switch %q -> %v, want %v", tc.value, got, tc.want)
		}
	}
}
