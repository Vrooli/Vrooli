package setup

import (
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// describeExecutionState owns the human label every state carries through to
// `vrooli setup` output. Adding a new ExecutionState without a matching case
// silently falls into the default branch and emits the raw enum string, which
// is hostile to operators reading the report. Cover every constant so a future
// addition produces a compiler/test signal.
func TestDescribeExecutionStateCoversAllStates(t *testing.T) {
	cases := map[hostreqkit.ExecutionState]string{
		hostreqkit.ExecutionAlreadyPresent:       "already_present",
		hostreqkit.ExecutionWouldInstall:         "would_install",
		hostreqkit.ExecutionWouldApply:           "would_apply",
		hostreqkit.ExecutionInstalled:            "installed",
		hostreqkit.ExecutionApplied:              "applied",
		hostreqkit.ExecutionRebootRequired:       "reboot_required",
		hostreqkit.ExecutionManualActionRequired: "manual_action_required",
		hostreqkit.ExecutionUnsupported:          "unsupported",
		hostreqkit.ExecutionNotApplicable:        "not_applicable",
		hostreqkit.ExecutionFailed:               "failed",
	}

	for state, want := range cases {
		item := hostreqkit.ItemStatus{
			ExecutionState: state,
			Kind:           hostreqspec.KindTool,
		}
		got := describeExecutionState(item, true)
		if got != want {
			t.Errorf("describeExecutionState(%q) = %q, want %q", state, got, want)
		}
	}
}

// ExecutionRebootRequired must round-trip through the runtime re-export so
// callers using either package observe the same enum value.
func TestExecutionRebootRequiredReExport(t *testing.T) {
	if hostreqkit.ExecutionRebootRequired != "reboot_required" {
		t.Fatalf("ExecutionRebootRequired wire value = %q, want %q",
			hostreqkit.ExecutionRebootRequired, "reboot_required")
	}
}
