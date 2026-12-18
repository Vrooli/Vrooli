// Package hostdesktop identifies a configured desktop for discovery. Only the
// signed desktop helper and the companion may observe it or send input.
package hostdesktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ID also names the signed desktop's exclusion lease before any discovery.
const ID = "host-desktop"

type Config struct {
	Display          string
	HelperConfigPath string
	HostNodeID       string
	SessionID        string
	SessionType      string
	WaylandDisplay   string
}

type Adapter struct {
	display, hostNodeID, sessionID string
	wayland                        bool
}

func NewWithConfig(config Config) *Adapter {
	a := &Adapter{
		display:    strings.TrimSpace(config.Display),
		hostNodeID: strings.TrimSpace(config.HostNodeID),
		sessionID:  strings.TrimSpace(config.SessionID),
		wayland:    strings.EqualFold(strings.TrimSpace(config.SessionType), "wayland") || strings.TrimSpace(config.WaylandDisplay) != "",
	}
	if a.display == "" && !a.wayland {
		a.display = helperDisplay(strings.TrimSpace(config.HelperConfigPath))
	}
	return a
}

// A helper binding can identify a display even when the inventory process
// has no DISPLAY. No Xauthority or other credentials belong in discovery.
func helperDisplay(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	var binding struct {
		Display *uint16 `json:"display"`
		Portal  string  `json:"wayland_backend"`
	}
	data, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	if err != nil || len(data) > 64<<10 || json.Unmarshal(data, &binding) != nil || binding.Display == nil || binding.Portal != "" {
		return ""
	}
	return fmt.Sprintf(":%d", *binding.Display)
}

func (a *Adapter) ID() string { return ID }

func (a *Adapter) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	declaration, err := a.Describe(ctx)
	if err != nil {
		return nil, err
	}
	if declaration.Status != strategy.StatusAvailable {
		return nil, nil
	}
	node := strings.TrimSpace(a.hostNodeID)
	if node == "" {
		node = "local"
	}
	session := strings.TrimSpace(a.sessionID)
	if session == "" {
		session = strings.TrimSpace(a.display)
	}
	if session == "" {
		session = "default"
	}
	return []strategy.Device{{
		ID:           ID,
		Name:         "Local desktop",
		Serial:       node + ":" + session,
		Model:        "Local desktop",
		Kind:         "desktop",
		StrategyID:   a.ID(),
		Transport:    "local",
		Health:       strategy.StatusAvailable,
		HealthReason: "desktop session configured; live capture requires admission",
		ObservedAt:   time.Now().UTC(),
	}}, nil
}

func (a *Adapter) Describe(context.Context) (strategy.Declaration, error) {
	const description = "The local desktop registered for user-session access"
	supported := []string{"linux", "darwin", "windows"}
	if unsupported, ok := strategy.ResolveHostSupport(a.ID(), description, supported); ok {
		return unsupported, nil
	}
	reason, next := "desktop access requires a signed user session", "Connect the signed desktop helper or the Bridge companion."
	configured := a.display != "" || a.sessionID != ""
	switch {
	case strategy.HostOS == "linux" && a.wayland:
		// Never advertise XWayland as the compositor's private desktop.
		reason, next, configured = "Wayland requires a portal-backed desktop session", "Choose the GNOME or KDE helper and approve sharing on the desktop.", false
	case strategy.HostOS == "windows":
		reason, next, configured = "the Windows desktop transport is unavailable", "Use a qualified desktop owner. Windows UI Automation is limited to local fixtures.", false
	case strategy.HostOS == "darwin":
		reason, next, configured = "macOS requires the Bridge companion", "Select the approved Mac in Web Console and check companion readiness.", false
	}
	d := strategy.UnavailableDeclaration(a.ID(), description, []strategy.Capability{
		{Name: strategy.CapInput, Reason: reason, NextAction: next},
		{Name: strategy.CapScreenshot, Reason: reason, NextAction: next},
		{Name: strategy.CapSemanticTree, Reason: reason, NextAction: next},
	}, next)
	d = strategy.WithSupportedHostOS(d, supported...)
	d.EvidenceClass = "structural-only"
	d.Promotable = false
	if configured {
		d.Status = strategy.StatusAvailable
		cap := d.Capabilities[strategy.CapScreenshot]
		cap.Status = strategy.StatusUnverified
		d.Capabilities[strategy.CapScreenshot] = cap
	}
	d.Tiers = strategy.Tiers(d)
	return d, nil
}
