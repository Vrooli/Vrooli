package agentharness

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/cli-core/guardmodes"
)

func TestGuardsAreListedAsTheyReallyAre(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	money, secret, hidden := hardStops.Guards.Money, hardStops.Guards.Secret, hardStops.Guards.HiddenEffect
	set := guardmodes.NewStore(dir)
	if err := set.SetSwitch(money.ID, !*money.OnByDefault, "test", "tester"); err != nil {
		t.Fatal(err)
	}
	if err := set.SetLogOnly(secret.ID, now.Add(time.Hour), "test", "tester"); err != nil {
		t.Fatal(err)
	}
	states, err := NewGuardModeStore(dir).Guards(now)
	if err != nil || len(states) != len(guardClasses) {
		t.Fatalf("states %+v, %v", states, err)
	}
	found := map[string]GuardState{}
	for _, state := range states {
		found[state.Check] = state
	}
	if got := found[money.ID]; got.On == *money.OnByDefault || got.ByDefault {
		t.Errorf("a switch: %+v", got)
	}
	if got := found[hidden.ID]; got.On != *hidden.OnByDefault || !got.ByDefault || got.LogOnlyUntil != nil {
		t.Errorf("no switch: %+v", got)
	}
	if got := found[secret.ID]; got.LogOnlyUntil == nil || !got.LogOnlyUntil.After(now) {
		t.Errorf("only writes down: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "guard-switches.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if states, err := NewGuardModeStore(dir).Guards(now); err == nil {
		t.Errorf("unreadable switches, and it says %+v", states)
	}
}
