package wiring

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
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

// guard is a made-up Vrooli that keeps the stop for payments.
type guard struct {
	list    string // What it answers instead, when a test gives it words.
	on      bool
	logOnly bool
	refuses bool // It says no, as to a coding agent.
	deaf    bool // It says yes and changes nothing.
	changes []string
}

func (g *guard) command(ctx context.Context, name string, args ...string) *exec.Cmd {
	line := name + " " + strings.Join(args, " ")
	if line == "vrooli-policy-runner guard-mode list" {
		until := ""
		if g.logOnly {
			until = `,"log_only_until":"2027-01-02T10:00:00Z"`
		}
		says := g.list
		if says == "" {
			says = fmt.Sprintf(`{"active":[],"guards":[{"check":"agent-guard:secret","on":true,"by_default":true},{"check":"agent-guard:money","on":%t%s}]}`, g.on, until)
		}
		if says == "fails" {
			return exec.CommandContext(ctx, "false")
		}
		return exec.CommandContext(ctx, "echo", says)
	}
	g.changes = append(g.changes, line)
	if g.refuses {
		return exec.CommandContext(ctx, "false")
	}
	if !g.deaf {
		switch {
		case strings.Contains(line, " set ") && strings.Contains(line, "--check agent-guard:money"):
			g.on = strings.Contains(line, "--state on")
		case strings.Contains(line, " disable --check agent-guard:money"):
			g.logOnly = false
		}
	}
	return exec.CommandContext(ctx, "true")
}

func askingFirst(t *testing.T, g *guard) setup.Setting {
	testutil.Swap(t, &doors.Command, g.command)
	return rules()["ask-before-paying"].(setup.Setting)
}

func TestAskingBeforePayingIsWhatVrooliReallyDoes(t *testing.T) {
	for name, one := range map[string]struct {
		guard guard
		want  string
	}{
		"on, also when it was changed in a terminal": {guard{on: true}, "on"},
		"off":                              {guard{}, "off"},
		"off with a temporary pause":       {guard{logOnly: true}, "off"},
		"it cannot be read":                {guard{list: "fails"}, ""},
		"an older program, without guards": {guard{list: `{"active":[]}`}, ""},
		"not a list":                       {guard{list: "agent-guard:money\ton"}, ""},
		"another list":                     {guard{list: `{"guards":[{"check":"agent-guard:secret","on":true}]}`}, ""},
		"a guard without its state":        {guard{list: `{"guards":[{"check":"agent-guard:money"}]}`}, ""},
		"guard mentioned twice":            {guard{list: `{"guards":[{"check":"agent-guard:money","on":true},{"check":"agent-guard:money","on":false}]}`}, ""},
		"unknown pause":                    {guard{list: `{"guards":[{"check":"agent-guard:money","on":true,"log_only_until":"later"}]}`}, ""},
	} {
		state, err := askingFirst(t, &one.guard).Read(t.Context())
		if state.Value != one.want || (err != nil) != (one.want == "") {
			t.Errorf("%s: %+v, %v", name, state, err)
		}
		if len(one.guard.changes) != 0 {
			t.Errorf("%s: reading changed it: %q", name, one.guard.changes)
		}
	}
}

func TestAskingBeforePayingIsChangedInVrooliItself(t *testing.T) {
	g := &guard{on: true, logOnly: true}
	rule := askingFirst(t, g)
	if state, err := rule.Read(t.Context()); err != nil || !strings.Contains(state.Label, "paused") || state.Value != "" {
		t.Errorf("temporary pause: %+v, %v", state, err)
	}
	if rule.Set(t.Context(), "invalid") == nil || len(g.changes) > 0 {
		t.Fatal("unknown value changed a guard")
	}
	for _, value := range []string{"on", "off"} {
		if err := rule.Set(t.Context(), value); err != nil {
			t.Fatal(err)
		}
		if state, err := rule.Read(t.Context()); err != nil || state.Value != value {
			t.Errorf("after %s it is %+v, %v", value, state, err)
		}
	}
	if want := []string{
		"vrooli guard-mode set --check agent-guard:money --state on --reason Chosen in the house rules",
		"vrooli guard-mode disable --check agent-guard:money --reason Chosen in the house rules",
		"vrooli guard-mode set --check agent-guard:money --state off --reason Chosen in the house rules",
	}; !slices.Equal(g.changes, want) {
		t.Errorf("it ran %q", g.changes)
	}
}

func TestAChangeThatVrooliDidNotMakeIsNotDone(t *testing.T) {
	for name, g := range map[string]*guard{"it refuses": {refuses: true}, "it changes nothing": {deaf: true}, "it does not say how it is": {list: "fails"}} {
		if err := askingFirst(t, g).Set(t.Context(), "on"); err == nil {
			t.Errorf("%s: it counts as done", name)
		}
	}
}

func TestNativeHelperStatusUsesOnlyTheManifestProbe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	root := filepath.Join("..", "..", "..", "..", "..")
	agents, err := setup.Agents(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	found := 0
	for _, one := range agents {
		probe := one.SignInProbe
		if probe == nil {
			continue
		}
		found++
		path := filepath.Join(dir, one.Binary)
		if filepath.Dir(path) != dir {
			t.Fatalf("unexpected test binary path %q", path)
		}
		if _, here := signedIn(t.Context(), one); here {
			t.Fatalf("found %s outside the temporary PATH", one.Binary)
		}
		script := "#!/bin/sh\n[ \"$*\" = \"$ARGS\" ] || exit 2\nprintf '%s\\n' \"$STATUS\"\nexit \"$EXIT\"\n"
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ARGS", strings.Join(probe.Args, " "))
		for _, check := range []struct{ status, exit, want string }{
			{probe.SignedInPrefixes[0] + "test account", "0", "in"}, {probe.SignedOutLines[0], "1", "out"}, {"unknown", "0", "unknown"}, {probe.SignedInPrefixes[0] + "test account", "1", "unknown"},
		} {
			t.Setenv("STATUS", check.status)
			t.Setenv("EXIT", check.exit)
			in, here := signedIn(t.Context(), one)
			got := "unknown"
			if in != nil {
				got = "out"
				if *in {
					got = "in"
				}
			}
			if !here || got != check.want {
				t.Errorf("%s got %s, want %s", one.ID, got, check.want)
			}
		}
		t.Logf("Checked declared local sign-in command for %s using a private executable", one.DisplayName)
	}
	if found == 0 {
		t.Fatal("no status probes")
	}
}
