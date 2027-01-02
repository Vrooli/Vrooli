package apis

import (
	"testing"
)

func TestRegisterExposesUniqueCommandsAndRejectsUnknownFlags(t *testing.T) {
	group := Register(nil)
	if group.Name != "apis" || !group.NeedsAPI || len(group.Subcommands) == 0 {
		t.Fatalf("invalid APIs command group: %#v", group)
	}
	seen := map[string]bool{}
	for _, command := range group.Subcommands {
		if command.Name == "" || command.Run == nil || seen[command.Name] {
			t.Fatalf("invalid or duplicate command registration: %#v", command)
		}
		seen[command.Name] = true
		if err := command.Run([]string{"--unknown-registration-test-flag"}); err == nil {
			t.Errorf("%s accepted an unknown flag", command.Name)
		}
		for _, alias := range command.Aliases {
			if alias == "" || seen[alias] {
				t.Errorf("duplicate or empty alias %q", alias)
			}
			seen[alias] = true
		}
	}
	if len(seen) != 21 {
		t.Fatalf("unexpected command and alias surface: %d entries", len(seen))
	}
}
