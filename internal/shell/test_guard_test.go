package shell

import (
	"os"
	"path/filepath"
	"testing"
)

func TestATestMayLookAtServicesButNotChangeThem(t *testing.T) {
	standIn := filepath.Join(t.TempDir(), "systemctl")
	if err := os.WriteFile(standIn, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		argv    []string
		refused bool
	}{
		{[]string{"systemctl", "--user", "restart", "vrooli-core.service"}, true},
		{[]string{"systemctl", "daemon-reload"}, true},
		{[]string{"sudo", "-n", "/usr/bin/systemctl", "enable", "--now", "docker"}, true},
		{[]string{"sudo", "-u", "somebody", "env", "XDG_RUNTIME_DIR=/run/user/1", "systemctl", "--user", "start", "x"}, true},
		{[]string{"launchctl", "asuser", "501", "launchctl", "kickstart", "gui/501/x"}, true},
		{[]string{"launchctl", "bootout", "gui/501/x"}, true},
		{[]string{"schtasks", "/Create", "/TN", "x"}, true},
		{[]string{"loginctl", "enable-linger", "somebody"}, true},
		{[]string{"systemctl", "--user", "show", "-p", "MainPID", "x"}, false},
		{[]string{"systemctl", "--version"}, false},
		{[]string{"launchctl", "asuser", "501", "launchctl", "print", "gui/501"}, false},
		{[]string{"schtasks", "/Query", "/TN", "x"}, false},
		{[]string{"echo", "systemctl", "restart"}, false},
		{[]string{standIn, "restart", "x"}, false},
	} {
		cmd := NewCommand(tc.argv[0], tc.argv[1:]...)
		if got := changesServices(cmd); got != tc.refused {
			t.Errorf("%v: changes services = %v, want %v", tc.argv, got, tc.refused)
		}
		if tc.refused && cmd.Run() == nil {
			t.Errorf("%v ran", tc.argv)
		}
	}
	if err := NewCommand(standIn, "restart").Run(); err != nil {
		t.Errorf("a test's own stand-in was refused: %v", err)
	}
}
