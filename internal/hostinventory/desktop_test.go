package hostinventory

import (
	"testing"

	"github.com/vrooli/vrooli/internal/shell/shelltest"
)

func TestOnlyAClearAnswerMakesAComputerAServer(t *testing.T) {
	const ask = "systemctl show display-manager.service -p LoadState --value"
	for name, tc := range map[string]struct {
		goos, says string
		files      platformFiles
		noSystemd  bool
		want       bool
	}{
		"a server":                  {says: "not-found\n", want: true},
		"a desktop":                 {says: "loaded\n"},
		"a desktop started by hand": {says: "not-found\n", files: platformFiles{"/usr/share/xsessions/i3.desktop": nil}},
		"a Wayland one":             {says: "not-found\n", files: platformFiles{"/usr/share/wayland-sessions/sway.desktop": nil}},
		"no answer":                 {},
		"no systemd":                {noSystemd: true},
		"a Linux inside Windows":    {says: "not-found\n", files: platformFiles{"/proc/version": []byte("Linux microsoft-standard-WSL2")}},
		"a Mac":                     {goos: "darwin", says: "not-found\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.goos == "" {
				tc.goos = "linux"
			}
			commands := &shelltest.Fake{Paths: map[string]string{"systemctl": "/usr/bin/systemctl"}, Outputs: map[string][]byte{ask: []byte(tc.says)}}
			if tc.noSystemd {
				commands = &shelltest.Fake{}
			}
			if got := (Collector{Commands: commands, Files: tc.files, GOOS: tc.goos}).withoutDesktop(t.Context()); got != tc.want {
				t.Errorf("a server: %v, want %v", got, tc.want)
			}
		})
	}
}
