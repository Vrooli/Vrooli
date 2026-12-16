package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"device-control/internal/desktophelper"
	"device-control/internal/native/atspi"
	"device-control/internal/native/wayland"
)

type portalDesktop interface {
	CheckSession(context.Context) error
	Close() error
}

// No observation, portal screen request, grant, or input is needed to bind the
// selected login. Native permission checks still apply at operation time.
func checkDesktop(ctx context.Context, config desktophelper.Config) (portalDesktop, error) {
	if config.WaylandBackend != "" {
		return wayland.NewForSession(ctx, config.WaylandBackend, config.SessionID)
	}
	return desktophelper.OpenX11Session(ctx, config.Display, config.XAuthorityFile, config.SessionID)
}

func preparePortalOwner(ctx context.Context, args []string, out, diagnostics io.Writer, check func(context.Context, desktophelper.Config) (portalDesktop, error)) error {
	flags := flag.NewFlagSet("prepare-portal-owner", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	var cfg desktophelper.Config
	flags.StringVar(&cfg.SessionID, "session", "", "Exact local graphical login ID")
	flags.StringVar(&cfg.WaylandBackend, "wayland", "", "Wayland compositor (gnome or kde)")
	display := flags.String("display", "", "X11 numeric display")
	flags.StringVar(&cfg.XAuthorityFile, "xauthority", "", "Private X11 authority file")
	flags.StringVar(&cfg.AccessibilitySocket, "accessibility-socket", "", "Explicit local AT-SPI bus socket for semantic fields")
	dir := flags.String("create", "", "Create a new private owner directory under an existing private parent (default: check only)")
	host := flags.String("host", "", "Enrolled Bridge host node ID")
	device := flags.String("device", "", "Existing Device Control device ID for the same desktop")
	pair := flags.Bool("confirm-on-desktop", false, "Confirm the first signed-in operator on this Wayland desktop")
	subject := flags.String("operator-subject", "", "Exact authenticated operator subject")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if runtime.GOOS != "linux" || flags.NArg() != 0 || cfg.SessionID == "" || cfg.SessionID == "active-user" || strings.TrimSpace(cfg.SessionID) != cfg.SessionID {
		return errors.New("select an exact Linux desktop login with --session")
	}
	if cfg.WaylandBackend != "" {
		if (cfg.WaylandBackend != "gnome" && cfg.WaylandBackend != "kde") || *display != "" || cfg.XAuthorityFile != "" {
			return errors.New("choose either --wayland gnome|kde or --display and --xauthority")
		}
	} else {
		n, err := strconv.ParseUint(*display, 10, 16)
		if err != nil || !filepath.IsAbs(cfg.XAuthorityFile) {
			return errors.New("X11 requires --display and an absolute --xauthority file")
		}
		cfg.Display = uint16(n)
	}
	if *dir != "" && (*host == "" || *device == "" || (*subject == "") != *pair || (*pair && cfg.WaylandBackend == "")) {
		return errors.New("--create requires --host, --device and either --operator-subject or --confirm-on-desktop (Wayland)")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	native, err := check(ctx, cfg)
	if err != nil {
		return fmt.Errorf("desktop login unavailable; check the selected session and host CLI: %w", err)
	}
	defer native.Close()
	if cfg.AccessibilitySocket != "" {
		cfg.AccessibilityBusID, err = atspi.RegistryID(ctx, cfg.AccessibilitySocket, native.CheckSession)
		if err != nil {
			return fmt.Errorf("accessibility registry unavailable: %w", err)
		}
	}
	if err = native.CheckSession(ctx); err != nil {
		return errors.New("desktop login changed during verification")
	}
	result := map[string]any{"session": cfg.SessionID, "login_verified": true, "accessibility_bus_verified": cfg.AccessibilityBusID != "", "created": false}
	if *dir != "" {
		var owner desktophelper.OwnerBootstrap
		if *pair {
			owner, err = desktophelper.CreatePairablePortalOwner(*dir, *host, *device, cfg)
		} else {
			owner, err = desktophelper.CreatePortalOwner(*dir, *host, *device, *subject, cfg)
		}
		if err != nil {
			return fmt.Errorf("cannot initialize private desktop owner: %w", err)
		}
		result["created"] = true
		result["device_control"] = map[string]string{"DEVICE_CONTROL_DESKTOP_OWNER_CONFIG": filepath.Join(*dir, "owner.json"), "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG": owner.HelperConfigPath}
		result["portal"] = map[string]string{"PORTAL_DESKTOP_OWNER_SOCKET": filepath.Join(*dir, "desktop-owner.sock")}
	}
	return json.NewEncoder(out).Encode(result)
}
