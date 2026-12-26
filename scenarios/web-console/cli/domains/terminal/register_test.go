package terminal

import "testing"

func TestRegisterExposesAgentTerminalOperations(t *testing.T) {
	group := Register(nil)
	want := map[string]bool{"screen": false, "send-text": false, "send-keys": false, "wait-idle": false}
	for _, command := range group.Subcommands {
		if _, ok := want[command.Name]; ok {
			want[command.Name] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("terminal command %q is missing", name)
		}
	}
}

func TestRegisterBuildsCommands(t *testing.T) {
	group := Register(nil)
	if len(group.Subcommands) == 0 {
		t.Fatal("Register() returned no subcommands")
	}
}
