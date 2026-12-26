package desktophelper

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

var errPromptUnavailable = errors.New("desktop confirmation is unavailable")
var errNotConfirmed = errors.New("desktop confirmation declined")

// Browser metadata alone cannot prove physical presence. Launch a fixed,
// local question on the validated login. No client text or launch parameters
// are accepted. The prompt is separate from compositor sharing consent.
func desktopPrompt(env environment.Reader, cfg Config) (func(context.Context) error, error) {
	return desktopQuestion(env, cfg, "Connect", "Connect this login to Device Control on this computer? Only allow this if you just chose Connect in Device Control. Opening the local desktop will allow viewing and control during this login. No account will be linked.")
}

func desktopQuestion(env environment.Reader, cfg Config, accept, message string) (func(context.Context) error, error) {
	if !InteractiveDesktopConsent(env) {
		// Interactive desktop consent is disabled by the deployment's single
		// policy. The caller still opens and verifies the login session; it just
		// shows no dialog. This is the one gate every desktop confirmation reads.
		return func(context.Context) error { return nil }, nil
	}
	vars := []string{"PATH=/usr/bin:/bin", "HOME=" + environment.Value(env, "HOME"), "LANG=" + environment.Value(env, "LANG")}
	title := "Device Control"
	names := []string{"/usr/bin/zenity"}
	if cfg.WaylandBackend != "" {
		dir := "/run/user/" + strconv.Itoa(os.Getuid())
		socket := environment.Value(env, "WAYLAND_DISPLAY")
		if socket == "" {
			socket = "wayland-0"
		}
		if filepath.Base(socket) != socket || strings.ContainsAny(socket, "\x00\r\n") || environment.Value(env, "XDG_RUNTIME_DIR") != dir {
			return nil, errPromptUnavailable
		}
		entry, err := os.Lstat(filepath.Join(dir, socket))
		if err != nil || entry.Mode()&os.ModeSocket == 0 {
			return nil, errPromptUnavailable
		}
		vars = append(vars, "GDK_BACKEND=wayland", "QT_QPA_PLATFORM=wayland", "WAYLAND_DISPLAY="+socket, "XDG_RUNTIME_DIR="+dir, "DBUS_SESSION_BUS_ADDRESS=unix:path="+dir+"/bus")
		if cfg.WaylandBackend == "kde" {
			names = []string{"/usr/bin/kdialog", "/usr/bin/zenity"}
		}
	} else {
		vars = append(vars, "GDK_BACKEND=x11", "DBUS_SESSION_BUS_ADDRESS=disabled:", "NO_AT_BRIDGE=1", "DISPLAY=:"+strconv.Itoa(int(cfg.Display)), "XAUTHORITY="+cfg.XAuthorityFile)
		names = append(names, "/usr/bin/xmessage")
	}
	for _, binary := range names {
		if _, err := exec.LookPath(binary); err != nil {
			continue
		}
		var args []string
		switch filepath.Base(binary) {
		case "zenity":
			args = []string{"--question", "--no-markup", "--default-cancel", "--title=" + title, "--ok-label=" + accept, "--cancel-label=Cancel", "--text=" + message}
		case "kdialog":
			args = []string{"--title", title, "--warningyesno", message, "--defaultno", "--yes-label", accept, "--no-label", "Cancel"}
		case "xmessage":
			args = []string{"-center", "-title", title, "-buttons", accept + ":0,Cancel:1", "-default", "Cancel", message}
		}
		return func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, args...)
			cmd.Env = vars
			cmd.WaitDelay = 250 * time.Millisecond
			err := cmd.Run()
			if ctx.Err() != nil || cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 {
				return errNotConfirmed
			}
			if err != nil {
				return errPromptUnavailable
			}
			return nil
		}, nil
	}
	return nil, errPromptUnavailable
}
