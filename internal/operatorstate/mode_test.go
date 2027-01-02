package operatorstate

import (
	"errors"
	"testing"
)

func TestALockedAppIsAlwaysOnWhateverIsStored(t *testing.T) {
	document := Document{Scenarios: map[string]ScenarioChoice{"a": {Mode: ModePutAway}, "b": {Mode: ModeWhenNeeded}}}
	for _, tc := range []struct {
		app    string
		locked bool
		want   Mode
	}{
		{"a", false, ModePutAway},
		{"a", true, ModeAlwaysOn},
		{"b", false, ModeWhenNeeded},
		{"never", false, ""},
		{"never", true, ModeAlwaysOn},
	} {
		if got := document.EffectiveMode(tc.app, tc.locked); got != tc.want {
			t.Errorf("EffectiveMode(%s, locked=%t) = %q, want %q", tc.app, tc.locked, got, tc.want)
		}
	}
}

func TestParseModeAcceptsOnlyTheThreeModes(t *testing.T) {
	for _, mode := range Modes() {
		if got, err := ParseMode(string(mode)); err != nil || got != mode {
			t.Errorf("ParseMode(%q) = %q, %v", mode, got, err)
		}
	}
	for _, value := range []string{"", "on", "Always_On", "enabled"} {
		if got, err := ParseMode(value); err == nil {
			t.Errorf("ParseMode(%q) = %q, want a refusal", value, got)
		}
	}
}

func TestTheRefusalCanBeTold(t *testing.T) {
	if !errors.Is(RefusePutAway("notes"), ErrPutAway) {
		t.Fatal("RefusePutAway is not ErrPutAway")
	}
}
