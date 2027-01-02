package agentharness

import (
	"testing"
	"time"
)

// withFloorDefaultsDisabled replaces the operator's embedded floor policy with
// "no defaults" so a test can exercise a floor's own enforcement, and restores
// it afterwards.
func withFloorDefaultsDisabled(t *testing.T) {
	t.Helper()
	previous := floorDefaultsLogOnly
	floorDefaultsLogOnly = func(string) bool { return false }
	t.Cleanup(func() { floorDefaultsLogOnly = previous })
}

func TestFloorDefaultsRelaxOnlyRecoverableFloors(t *testing.T) {
	for _, check := range []string{
		"agent-floor:operator-only",
		"agent-floor:deletion-repository-tree",
		"agent-floor:deletion-repository-pattern",
	} {
		if !floorDefaultsLogOnly(check) {
			t.Fatalf("%s should default to log-only", check)
		}
	}
	for _, check := range []string{
		"agent-floor:deletion-home",
		"agent-floor:deletion-outside",
		"agent-floor:deletion-unresolved",
		"agent-floor:deletion-project-config",
		"agent-floor:deletion-temporary-root",
		"agent-floor:deletion-repository-root",
		"agent-floor:deletion-repository-history",
		"agent-guard:secret",
	} {
		if floorDefaultsLogOnly(check) {
			t.Fatalf("%s must keep its enforcement by default", check)
		}
	}
}

func TestOperatorOnlyFloorDefaultsToLogOnlyAndRelaxesUnderAMode(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	event := ToolEvent{Runner: "claude-code", Tool: "Bash", Shell: "make rebaseline", WorkingDirectory: "/home/op/Vrooli"}

	// By default the operator relaxes the operator-only floor: it is allowed with
	// audited CHECK_LOG_ONLY evidence even with no mode set.
	runtime, _ := guardTestRuntime(t, now)
	relaxed, err := runtime.Evaluate(event)
	if err != nil {
		t.Fatal(err)
	}
	if relaxed.Action != ActionAllow {
		t.Fatalf("the operator-only floor defaults to log-only, got %s: %s", relaxed.Action, relaxed.Reason)
	}
	marked := false
	for _, evidence := range relaxed.Evidence {
		marked = marked || evidence.Code == "CHECK_LOG_ONLY"
	}
	if !marked {
		t.Fatal("a relaxed floor must carry CHECK_LOG_ONLY evidence")
	}

	// With the default policy off the floor asks; a log-only mode then relaxes it.
	withFloorDefaultsDisabled(t)
	runtime, modes := guardTestRuntime(t, now)
	blocked, err := runtime.Evaluate(event)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Action != ActionAsk {
		t.Fatalf("without a mode or default = %s, want an operator-only ask", blocked.Action)
	}
	if err := modes.SetLogOnly("agent-floor:operator-only", now.Add(time.Hour), "repair window", "operator"); err != nil {
		t.Fatalf("SetLogOnly: %v", err)
	}
	relaxed, err = runtime.Evaluate(event)
	if err != nil {
		t.Fatal(err)
	}
	if relaxed.Action != ActionAllow {
		t.Fatalf("with a log-only mode = %s, want allow", relaxed.Action)
	}
}

func TestOperatorOnlyCommandsAskTheOperatorUnderEveryProfile(t *testing.T) {
	withFloorDefaultsDisabled(t)
	for _, shell := range []string{
		"make rebaseline",
		"cd /home/op/Vrooli && make rebaseline",
		"make -C /home/op/Vrooli rebaseline",
		"vrooli runtime update rebaseline ./candidate --hub",
		"bash -c 'make rebaseline'",
		"env FOO=1 make rebaseline",
		"vrooli runtime update rebaseline /repo/.vrooli/build/vrooli",
		"/home/op/.vrooli/bin/vrooli runtime update disable",
		"vrooli runtime update enroll --json",
		"vrooli runtime update retry ./candidate",
		"go run ./cmd/vrooli runtime update rebaseline .vrooli/build/vrooli",
		"go run ./cmd/vrooli/ runtime update disable",
		// Home-relative and variable paths: the last path segment decides.
		"~/.vrooli/bin/vrooli runtime update disable",
		"$HOME/.vrooli/bin/vrooli runtime update disable",
		`"$HOME/.vrooli/bin/vrooli" runtime update enroll`,
		"~/Vrooli/.vrooli/build/vrooli runtime update rebaseline x",
		"$UNSET_ROOT/build/vrooli runtime update retry ./c",
		// A name only known at run time fails closed on its arguments.
		"$(command -v vrooli) runtime update disable",
		// The installed watchdog's own enrollment and retry modes.
		"~/.vrooli/libexec/vrooli-watchdog --disable-core-updates",
		"/home/op/.vrooli/libexec/vrooli-watchdog --enroll-core-updates",
		"vrooli-watchdog --retry-core-update ./candidate /repo",
		// Wrappers and relaunchers.
		"setsid make rebaseline",
		"setsid -f vrooli runtime update disable",
		"script -qec 'make rebaseline' /dev/null",
		"script --command='vrooli runtime update enroll' /dev/null",
		"flock /tmp/rb.lock make rebaseline",
		"flock -w 5 /tmp/rb.lock -c 'make rebaseline'",
		"tmux send-keys -t ops 'make rebaseline' Enter",
		"tmux new-window 'vrooli runtime update disable'",
		"systemd-run --user --scope make rebaseline",
		"watch -n 60 make rebaseline",
		"ssh localhost make rebaseline",
		"parallel make ::: rebaseline",
		"echo rebaseline | xargs make",
		"echo disable | xargs vrooli runtime update",
		"echo | xargs -I{} vrooli runtime update disable",
	} {
		for _, profile := range []RolloutProfile{ProfileAdvisory, ProfileGuided, ProfileGuarded, ProfileEnforcing} {
			decision, err := Runtime{Profile: profile}.Evaluate(ToolEvent{Runner: "claude-code", Tool: "Bash", Shell: shell, WorkingDirectory: "/home/op/Vrooli"})
			if err != nil {
				t.Fatal(err)
			}
			if decision.Action != ActionAsk || decision.Risk != RiskOperatorOnly || decision.Reason == "" {
				t.Fatalf("%q under %s = %s/%s, want an operator-only ask", shell, profile, decision.Action, decision.Risk)
			}
		}
	}
}

func TestOrdinaryCommandsAreNotOperatorOnly(t *testing.T) {
	withFloorDefaultsDisabled(t)
	for _, shell := range []string{
		"make install",
		"make rebaseline-dry-run",
		"vrooli runtime update rebaseline ./candidate --dry-run",
		"make help",
		`grep -n "make rebaseline" docs/resources/deployment-contract.md`,
		"vrooli runtime update status --json",
		"vrooli runtime update apply ./candidate",
		"vrooli runtime update rebaseline ./candidate --force --reason=additive-schema",
		"vrooli version --state-format",
		"echo rebaseline",
		"~/.vrooli/bin/vrooli runtime update status",
		"$(command -v vrooli) scenario status",
		"vrooli-watchdog --submit-enrolled-core-update ./candidate /repo",
		"ls scenarios | xargs -I{} make -C scenarios/{} test",
		"git diff --name-only | xargs make lint",
		"tmux new-window htop",
		"ssh host 'journalctl -u vrooli'",
		"setsid make install",
		"script -qec 'make test' /dev/null",
	} {
		decision, err := Runtime{Profile: ProfileAdvisory}.Evaluate(ToolEvent{Runner: "claude-code", Tool: "Bash", Shell: shell, WorkingDirectory: "/home/op/Vrooli"})
		if err != nil {
			t.Fatal(err)
		}
		if decision.Risk == RiskOperatorOnly {
			t.Fatalf("%q was classified operator-only", shell)
		}
	}
}
