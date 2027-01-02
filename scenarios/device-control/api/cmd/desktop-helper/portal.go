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

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

func preparePortalOwner(ctx context.Context, args []string, out, diagnostics io.Writer, check desktophelper.OpenLogin) error {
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
	device := flags.String("device", hostdesktop.ID, "Device Control exclusion ID for this desktop")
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
		return errors.New("--create requires --host, a valid desktop ID and either --operator-subject or --confirm-on-desktop (Wayland)")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	err := desktophelper.VerifyLogin(ctx, &cfg, check, nil)
	if err != nil {
		return err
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
