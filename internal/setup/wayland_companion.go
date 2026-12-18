package setup

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func waylandCompositor(selection, session, desktops string) string {
	if session != "wayland" || (selection != "" && selection != "all" && !slices.Contains(splitSelection(selection), "device-control")) {
		return ""
	}
	for _, name := range strings.Split(strings.ToLower(desktops), ":") {
		if name == "gnome" || name == "kde" {
			return name
		}
	}
	return ""
}

// Only manage a fresh installation or the enabled active-user configuration
// for this checkout. Preserve an explicit disable, pinned login or custom unit.
func companionManaged(root, home, compositor string) bool {
	units := filepath.Join(home, ".config/systemd/user")
	src := filepath.Join(root, "scenarios/device-control/ops/desktop-companion")
	const socket = "vrooli-desktop-companion.socket"
	const service = "vrooli-desktop-companion.service"
	env := filepath.Join(home, ".config/vrooli/desktop-companion-wayland.env")
	enabled := filepath.Join(units, "graphical-session.target.wants", socket)
	fresh := true
	for _, path := range []string{env, enabled, filepath.Join(units, socket), filepath.Join(units, service), filepath.Join(home, ".vrooli/bin/device-control-companion")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			fresh = false
			break
		}
	}
	if fresh {
		return true
	}
	if _, err := os.Stat(enabled); err != nil {
		return false
	}
	for target, source := range map[string]string{socket: socket, service: "vrooli-desktop-companion-wayland.service"} {
		current, err := os.ReadFile(filepath.Join(units, target))
		if err != nil {
			return false
		}
		expected, err := os.ReadFile(filepath.Join(src, source))
		if err != nil || !bytes.Equal(current, expected) {
			return false
		}
	}
	config, err := os.ReadFile(env)
	return err == nil && string(config) == fmt.Sprintf("VROOLI_ROOT=%q\nVROOLI_DESKTOP_SESSION=\"active-user\"\nVROOLI_DESKTOP_COMPOSITOR=%q\n", root, compositor)
}

func (f setupFlow) provisionWaylandCompanion(resolved resolvedSetup) error {
	if runtime.GOOS != "linux" || f.opts.BootstrapOnly || os.Geteuid() == 0 || f.home != os.Getenv("HOME") || os.Getenv("WAYLAND_DISPLAY") == "" || os.Getenv("SSH_CONNECTION") != "" {
		return nil
	}
	compositor := waylandCompositor(f.opts.Scenarios, os.Getenv("XDG_SESSION_TYPE"), os.Getenv("XDG_CURRENT_DESKTOP"))
	if compositor == "" {
		return nil
	}
	dir := filepath.Join(f.root, "scenarios/device-control")
	installer := filepath.Join(dir, "ops/desktop-companion/install-linux")
	if _, err := os.Stat(installer); os.IsNotExist(err) {
		return nil
	}
	if !companionManaged(f.root, f.home, compositor) {
		fmt.Fprintln(f.stdout, "[INFO]    Preserving disabled or customized desktop companion")
		return nil
	}
	fmt.Fprintf(f.stdout, "[INFO]    Device Control will install the %s Wayland user socket. At first use, select the screen and allow remote interaction. If GNOME shows Remember This Selection, leave it checked to reuse your choice.\n", compositor)
	if f.opts.DryRun {
		return nil
	}
	session, _ := resolved.ensure.SetupPrivilegeSession.(desktopPackageSession)
	if err := f.ensureDesktopMedia(resolved.report.Host.PackageManager, session); err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "vrooli-companion-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	binary := filepath.Join(stage, "device-control-companion")
	for step, cmd := range []*exec.Cmd{
		exec.CommandContext(f.opts.Context, "go", "-C", filepath.Join(dir, "api"), "build", "-trimpath", "-o", binary, "./cmd/desktop-companion"),
		exec.CommandContext(f.opts.Context, installer, "--wayland", binary, "active-user", compositor),
	} {
		// Re-running the installer restarts an active service and drops its grant.
		if step == 1 && sameCompanionBinary(binary, filepath.Join(f.home, ".vrooli/bin/device-control-companion")) {
			fmt.Fprintln(f.stdout, "[INFO]    Desktop companion already current")
			return nil
		}
		cmd.Stdout, cmd.Stderr = f.stdout, f.stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("provision Wayland desktop companion with %s: %w", cmd.Path, err)
		}
	}
	return nil
}

func sameCompanionBinary(built, installed string) bool {
	digest := func(path string) ([]byte, error) {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		h := sha256.New()
		_, err = io.Copy(h, file)
		return h.Sum(nil), err
	}
	info, err := os.Stat(installed)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0100 == 0 {
		return false
	}
	before, err := digest(installed)
	if err != nil {
		return false
	}
	after, err := digest(built)
	return err == nil && bytes.Equal(before, after)
}
