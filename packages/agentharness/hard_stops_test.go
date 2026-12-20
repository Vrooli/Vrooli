package agentharness

import (
	"strings"
	"testing"
	"time"
)

func TestHardStopPolicyLoadsAndRefusesTypos(t *testing.T) {
	if _, err := loadHardStops(hardStopsJSON); err != nil {
		t.Fatalf("embedded hard_stops.json: %v", err)
	}
	misspelled := strings.Replace(string(hardStopsJSON), `"transports"`, `"transport"`, 1)
	if _, err := loadHardStops([]byte(misspelled)); err == nil {
		t.Fatal("a misspelled key must be refused, not silently ignored")
	}
	emptied := strings.Replace(string(hardStopsJSON), `"checkout_words": ["checkout"]`, `"checkout_words": []`, 1)
	if _, err := loadHardStops([]byte(emptied)); err == nil || !strings.Contains(err.Error(), "checkout_words") {
		t.Fatalf("an empty list must be refused by name, got %v", err)
	}
}

// The guard judges what a command does, not the words its data carries. A shell
// harness that delivers the command line in the tool's argument (OpenCode does)
// must be reduced to its acting text exactly like one that uses "shell", so a
// data mention of a publishing command is not read as performing it.
func TestShellCommandDeliveredAsArgumentIsReducedNotScannedAsData(t *testing.T) {
	for _, tc := range []struct {
		name    string
		shell   string
		command string
		want    HardStopClass
	}{
		{name: "data token in a display command", command: `printf '%s\n' 'gh.pr.comment'`},
		{name: "publishing words inside a search pattern", command: `grep -rn "git push" docs/ | head`},
		{name: "real git push", command: `git push origin main`, want: HardStopOutsideMessage},
		{name: "real pr comment", command: `gh pr comment 5 --body "ship it"`, want: HardStopOutsideMessage},
		{name: "same action via shell field", shell: `git push origin main`, want: HardStopOutsideMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := ToolEvent{Runner: "opencode", Tool: "bash", Shell: tc.shell}
			if tc.shell == "" {
				event.Arguments = []string{tc.command}
			}
			if err := event.Normalize(time.Now()); err != nil {
				t.Fatal(err)
			}
			if got := hardStopForEvent(event); got != tc.want {
				t.Fatalf("hard stop = %q, want %q", got, tc.want)
			}
		})
	}
}
