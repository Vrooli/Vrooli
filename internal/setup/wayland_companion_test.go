package setup

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWaylandCompanionSelection(t *testing.T) {
	for _, tc := range []struct{ scenarios, session, desktop, want string }{
		{"", "wayland", "ubuntu:GNOME", "gnome"},
		{"all", "wayland", "KDE", "kde"},
		{"foo,device-control", "wayland", "GNOME", "gnome"},
		{"none", "wayland", "GNOME", ""},
		{"foo", "wayland", "GNOME", ""},
		{"", "x11", "GNOME", ""},
		{"", "wayland", "other", ""},
	} {
		if got := waylandCompositor(tc.scenarios, tc.session, tc.desktop); got != tc.want {
			t.Errorf("%v got %q", tc, got)
		}
	}
}

func TestWaylandCompanionSetup(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("Linux desktop account only")
	}
	home, root := t.TempDir(), t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"HOME": home, "PATH": root, "XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "ubuntu:GNOME", "WAYLAND_DISPLAY": "wayland-0", "SSH_CONNECTION": ""} {
		t.Setenv(k, v)
	}
	write(filepath.Join(root, "go"), "#!/bin/sh\n[ \"$3\" = build ] && [ \"$7\" = ./cmd/desktop-companion ] && echo fixture > \"$6\"\n")
	src := filepath.Join(root, "scenarios/device-control/ops/desktop-companion")
	write(filepath.Join(src, "install-linux"), "#!/bin/sh\n[ -s \"$2\" ] && echo \"$1 $3 $4\" >> \"$HOME/receipt\"\n")
	var out bytes.Buffer
	flow := setupFlow{home: home, root: root, opts: Options{Context: context.Background(), DryRun: true}, stdout: &out, stderr: &out}
	run := func() {
		t.Helper()
		if err := flow.provisionWaylandCompanion(resolvedSetup{}); err != nil {
			t.Fatalf("%v %s", err, out.String())
		}
	}
	run()
	if !bytes.Contains(out.Bytes(), []byte("At first use, select the screen and allow remote interaction")) {
		t.Fatal(out.String())
	}
	flow.opts.DryRun = false
	run()
	units := filepath.Join(home, ".config/systemd/user")
	const socket = "vrooli-desktop-companion.socket"
	write(filepath.Join(units, socket), "socket")
	write(filepath.Join(src, socket), "socket")
	write(filepath.Join(units, "vrooli-desktop-companion.service"), "unit")
	write(filepath.Join(src, "vrooli-desktop-companion-wayland.service"), "unit")
	env := filepath.Join(home, ".config/vrooli/desktop-companion-wayland.env")
	write(env, "VROOLI_ROOT=\""+root+"\"\nVROOLI_DESKTOP_SESSION=\"active-user\"\nVROOLI_DESKTOP_COMPOSITOR=\"gnome\"\n")
	run()
	write(filepath.Join(units, "graphical-session.target.wants", socket), "socket")
	run()
	write(filepath.Join(home, ".vrooli/bin/device-control-companion"), "fixture\n")
	run()
	write(filepath.Join(home, ".vrooli/bin/device-control-companion"), "old")
	write(env, "custom")
	run()
	got, err := os.ReadFile(filepath.Join(home, "receipt"))
	if err != nil || string(got) != "--wayland active-user gnome\n--wayland active-user gnome\n" {
		t.Fatalf("receipt %q, %v", got, err)
	}
}

type mediaFixture struct {
	active bool
	dir    string
	calls  []string
}

func (m *mediaFixture) Active() bool { return m.active }
func (m *mediaFixture) InstallPackage(manager, name string) error {
	m.calls = append(m.calls, manager+"/"+name)
	return os.WriteFile(filepath.Join(m.dir, "ffmpeg"), []byte("#!/bin/sh\necho ' V..... libvpx VP8'\n"), 0o700)
}

func TestWaylandMediaSession(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux fixtures")
	}
	m := &mediaFixture{dir: t.TempDir()}
	t.Setenv("PATH", m.dir)
	for tool, body := range map[string]string{"gst-launch-1.0": "exit 0", "gst-inspect-1.0": "exit 0", "ffmpeg": "echo ' V..... libvpx-vp9 VP9'"} {
		if err := os.WriteFile(filepath.Join(m.dir, tool), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var warnings bytes.Buffer
	f := setupFlow{opts: Options{Context: context.Background()}, stderr: &warnings}
	run := func() {
		t.Helper()
		if err := f.ensureDesktopMedia("apt-get", m); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if len(m.calls) != 0 || !bytes.Contains(warnings.Bytes(), []byte("FFmpeg with libvpx")) {
		t.Fatalf("idle worker %v %s", m.calls, warnings.String())
	}
	warnings.Reset()
	m.active = true
	run()
	run()
	if len(m.calls) != 1 || m.calls[0] != "apt-get/ffmpeg" || warnings.Len() != 0 {
		t.Fatalf("active worker %v %s", m.calls, warnings.String())
	}
}
