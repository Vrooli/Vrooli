package wiring

import (
	"context"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

// A question that is joined to nothing ends the whole program when it is asked.
func TestEveryQuestionAboutAnAgentIsJoined(t *testing.T) {
	joined := reflect.ValueOf(eyes)
	for i := range joined.NumField() {
		if joined.Field(i).IsZero() {
			t.Errorf("%s is joined to nothing", joined.Type().Field(i).Name)
		}
	}
}

// The word is the broker's own, and the installed vrooli keeps it.
func TestHeavyJobsAreAskedOfTheInstalledVrooli(t *testing.T) {
	var asked []string
	says := `{"entries":[{"key":"agent_tasks","value":"off"}]}`
	testutil.Swap(t, &doors.Command, func(ctx context.Context, name string, args ...string) *exec.Cmd {
		asked = append(asked, name+" "+strings.Join(args, " "))
		if says == "" {
			return exec.CommandContext(ctx, "false")
		}
		return exec.CommandContext(ctx, "echo", says)
	})
	rule := rules()["heavy-jobs"].(setup.Setting)
	if state, err := rule.Read(t.Context()); err != nil || state.Value != "off" || state.Label == "" {
		t.Errorf("state = %+v, %v", state, err)
	}
	if err := rule.Set(t.Context(), "on"); err != nil {
		t.Error(err)
	}
	if want := []string{"vrooli capacity policy get agent_tasks --json", "vrooli capacity policy set agent_tasks on --json"}; !slices.Equal(asked, want) {
		t.Errorf("asked = %q", asked)
	}
	var name string
	for name, says = range map[string]string{"an older vrooli": "", "another word": `{"entries":[]}`} {
		if state, err := rule.Read(t.Context()); err == nil {
			t.Errorf("%s: %+v", name, state)
		}
	}
	says = ""
	if rule.Set(t.Context(), "on") == nil {
		t.Error("what was not stored counts as stored")
	}
}
