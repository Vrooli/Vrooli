package scenariocli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

func TestModeRequestsAreReadOrRefused(t *testing.T) {
	for line, want := range map[string]ModeRequest{
		"":                                    {},
		"notes":                               {App: "notes"},
		"notes when_needed":                   {App: "notes", Mode: operatorstate.ModeWhenNeeded},
		"--move-over --dry-run":               {MoveOver: true, DryRun: true},
		"--move-over --dry-run --keep-on a,b": {MoveOver: true, DryRun: true, KeepOn: "a,b"},
		"--move-over --plan ab --keep-on all": {MoveOver: true, Plan: "ab", KeepOn: "all"},
		"--move-over --undo":                  {MoveOver: true, Undo: true},
		"--move-over --plan ab":               {MoveOver: true, Plan: "ab"},
		"notes put_away --json":               {App: "notes", Mode: operatorstate.ModePutAway, JSON: true},
	} {
		got, err := ParseModeRequest(false, strings.Fields(line))
		if err != nil || got != want {
			t.Errorf("mode %s = %+v, %v; want %+v", line, got, err, want)
		}
	}
	for _, line := range []string{"--keep-on all", "--move-over --undo --keep-on all", "notes sometimes", "--dry-run", "--undo", "--plan ab", "--move-over", "--move-over --plan ab --dry-run", "--move-over --dry-run --undo", "notes --move-over", "notes always_on more"} {
		if got, err := ParseModeRequest(false, strings.Fields(line)); err == nil {
			t.Errorf("mode %s was accepted as %+v", line, got)
		}
	}
}

func TestWakeNeedsAnApp(t *testing.T) {
	if _, err := ParseWakeRequest(false, nil); err == nil {
		t.Error("waking nothing was accepted")
	}
	if got, err := ParseWakeRequest(false, []string{"notes", "--json"}); err != nil || got != (WakeRequest{App: "notes", JSON: true}) {
		t.Errorf("wake notes --json = %+v, %v", got, err)
	}
}

func TestModesAndTheMoveReadAsSentences(t *testing.T) {
	var out bytes.Buffer
	if err := RenderModes(&out, []controlplane.App{
		{ID: "door", Mode: operatorstate.ModeAlwaysOn, Locked: true, State: controlplane.StateRunning},
		{ID: "never", State: controlplane.StateNotInstalled},
	}); err != nil {
		t.Fatal(err)
	}
	if said := out.String(); !strings.Contains(said, "Vrooli needs it") || strings.Contains(said, "never") {
		t.Errorf("modes = %q", said)
	}
	for moved, want := range map[string]string{"": "--move-over --plan 0a1b", "2026-12-25": "--undo"} {
		out.Reset()
		if err := RenderMove(&out, controlplane.Move{MovedAt: moved, Plan: "0a1b", Changes: []operatorstate.ModeChange{{App: "notes", Mode: operatorstate.ModeAlwaysOn, Why: "it was running"}}}); err != nil {
			t.Fatal(err)
		}
		if said := out.String(); !strings.Contains(said, want) || !strings.Contains(said, "because it was running") {
			t.Errorf("move = %q, want %q", said, want)
		}
	}
}
