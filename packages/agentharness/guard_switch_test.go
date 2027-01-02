package agentharness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var spending = ToolEvent{Runner: "codex", Tool: "stripe", Arguments: []string{"charge"}}

// Only the money guard ships off. The operator turns it on, and any guard off,
// for this machine and without an end.
func TestGuardSwitchWinsOverTheShippedDefault(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	runtime, modes := guardTestRuntime(t, now)
	stopped := func(event ToolEvent) bool {
		t.Helper()
		decision, err := runtime.Evaluate(event)
		if err != nil {
			t.Fatal(err)
		}
		return decision.Action == ActionDeny
	}
	if stopped(spending) || !stopped(chatSend) {
		t.Fatal("by default money must pass and an outside message must stop")
	}
	set := func(check string, on bool) {
		t.Helper()
		if err := modes.core().SetSwitch(check, on, "test", "operator"); err != nil {
			t.Fatal(err)
		}
	}
	set("agent-guard:money", true)
	set("agent-guard:outside-message", false)
	runtime.Now = func() time.Time { return now.AddDate(1, 0, 0) }
	if !stopped(spending) || stopped(chatSend) {
		t.Fatal("a switch must win over the default and must not run out")
	}
	for _, check := range []string{"agent-guard:money", "agent-guard:outside-message"} {
		if err := modes.core().ClearSwitch(check, "test", "operator"); err != nil {
			t.Fatal(err)
		}
	}
	if stopped(spending) || !stopped(chatSend) {
		t.Fatal("clearing a switch must return the guard to its default")
	}
	if err := os.WriteFile(filepath.Join(modes.Dir, "guard-switches.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if stopped(spending) || !stopped(chatSend) {
		t.Fatal("switches that cannot be read must leave every guard at its default")
	}
	if err := modes.core().SetSwitch("agent-floor:operator-only", false, "test", "operator"); err == nil {
		t.Fatal("a check without a switch must be refused")
	}
}

// One action can concern two guards. The one that is off, or relaxed, must not
// hide it from the other.
func TestAGuardThatIsOffHidesNothingFromTheOthers(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	both := ToolEvent{Runner: "codex", Tool: "shell", Shell: "stripe charge; git push origin main"}
	for _, relax := range []string{"off", "log only"} {
		t.Run(relax, func(t *testing.T) {
			runtime, modes := guardTestRuntime(t, now)
			if relax == "log only" {
				if err := modes.core().SetSwitch("agent-guard:money", true, "test", "operator"); err != nil {
					t.Fatal(err)
				}
				if err := modes.SetLogOnly("agent-guard:money", now.Add(time.Hour), "test", "operator"); err != nil {
					t.Fatal(err)
				}
			}
			decision, err := runtime.Evaluate(both)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Action != ActionDeny || decision.EvaluatorID != "agent-guard:outside-message" {
				t.Fatalf("the push was not stopped: %+v", decision)
			}
		})
	}
}

func TestEveryGuardMustStateItsDefault(t *testing.T) {
	missing := strings.Replace(string(hardStopsJSON), `"on_by_default": false,`, "", 1)
	if _, err := loadHardStops([]byte(missing)); err == nil || !strings.Contains(err.Error(), "on_by_default") {
		t.Fatalf("a guard without a stated default must be refused by name, got %v", err)
	}
}
