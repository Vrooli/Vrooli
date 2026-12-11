package screenrecording

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/envkit-go"
)

// DisplayManager creates and manages virtual displays for headless rendering.
type DisplayManager interface {
	// CreateDisplay starts a virtual display and returns the display ID (e.g. ":99"),
	// a cleanup function that stops the display, and any error.
	CreateDisplay(width, height int) (displayID string, cleanup func(), err error)

	// CreateManagedDisplay starts a virtual display and returns a ManagedDisplay
	// handle that can be queried and shared across subsystems.
	CreateManagedDisplay(width, height int) (*ManagedDisplay, error)
}

// ManagedDisplay represents a virtual display with queryable lifecycle state.
type ManagedDisplay struct {
	DisplayID     string
	Width, Height int
	WindowManager string
	Titlebar      bool
	xvfbCmd       *exec.Cmd
	wmProcess     *os.Process
	privateDir    string
	authorityFile string
	mu            sync.Mutex
	stopped       bool
}

// Stop idempotently shuts down the display and its window manager.
func (d *ManagedDisplay) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return
	}
	d.stopped = true
	if d.wmProcess != nil {
		_ = d.wmProcess.Kill()
		_, _ = d.wmProcess.Wait()
	}
	if d.xvfbCmd != nil && d.xvfbCmd.Process != nil {
		if d.privateDir != "" {
			stopPrivateXvfb(d.xvfbCmd)
		} else {
			_ = d.xvfbCmd.Process.Kill()
			_ = d.xvfbCmd.Wait()
		}
	}
	if d.privateDir != "" {
		if err := os.RemoveAll(d.privateDir); err != nil {
			slog.Warn("failed to remove private display files", "display", d.DisplayID, "error", err)
		}
	}
}

// X11AuthorityFile returns the session-owned X11 authority for a private display.
func (d *ManagedDisplay) X11AuthorityFile() string { return d.authorityFile }

// IsRunning reports whether the display has not been stopped.
func (d *ManagedDisplay) IsRunning() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.stopped
}

// XvfbDisplayManager implements DisplayManager using Xvfb on Linux.
type XvfbDisplayManager struct {
	colorDepth int
	mu         sync.RWMutex
	metadata   map[string]WindowManagerMetadata
}

// WindowManagerMetadata describes the compositor started for one display.
type WindowManagerMetadata struct {
	Name     string
	Titlebar bool
}

// NewDisplayManager creates a display manager appropriate for the current platform.
// On Linux it returns an Xvfb-based manager; on other platforms it returns one
// that simply reports the system display.
func NewDisplayManager() DisplayManager {
	if runtime.GOOS == "linux" {
		return NewXvfbDisplayManager()
	}
	return &systemDisplayManager{}
}

func NewXvfbDisplayManager() *XvfbDisplayManager {
	return &XvfbDisplayManager{colorDepth: 24}
}

// findAvailableDisplay probes display numbers starting at 99 to find one
// that is not already in use. It uses xdpyinfo to check each display,
// which works regardless of whether the X server listens on TCP, Unix
// sockets, or abstract sockets.
func findAvailableDisplay() (string, error) {
	for n := 99; n < 200; n++ {
		display := fmt.Sprintf(":%d", n)
		cmd := exec.Command("xdpyinfo", "-display", display)
		if err := cmd.Run(); err != nil {
			// xdpyinfo failed — display is not in use.
			return display, nil
		}
	}
	return "", fmt.Errorf("no available X display number found in range :99–:199")
}

// CreateManagedDisplay starts Xvfb on an available display number, launches a
// lightweight window manager (best-effort), and waits for the display to
// be ready. Returns a ManagedDisplay handle for lifecycle management.
func (m *XvfbDisplayManager) CreateManagedDisplay(width, height int) (*ManagedDisplay, error) {
	display, err := findAvailableDisplay()
	if err != nil {
		return nil, err
	}
	md := &ManagedDisplay{DisplayID: display, Width: width, Height: height}
	cmd := m.xvfbCommand(width, height, display)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start Xvfb on %s: %w", display, err)
	}
	md.xvfbCmd = cmd
	if err := md.awaitReady(); err != nil {
		md.Stop()
		return nil, err
	}
	m.mu.Lock()
	if m.metadata == nil {
		m.metadata = make(map[string]WindowManagerMetadata)
	}
	m.metadata[display] = WindowManagerMetadata{Name: md.WindowManager, Titlebar: md.Titlebar}
	m.mu.Unlock()
	return md, nil
}

func (m *XvfbDisplayManager) xvfbCommand(width, height int, args ...string) *exec.Cmd {
	resolution := fmt.Sprintf("%dx%dx%d", width, height, m.colorDepth)
	args = append(args, "-screen", "0", resolution, "+extension", "GLX", "+render", "-noreset")
	return exec.Command("Xvfb", args...)
}

func (d *ManagedDisplay) awaitReady() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	environment := []string{"DISPLAY=" + d.DisplayID}
	if d.authorityFile != "" {
		environment = append(environment, "XAUTHORITY="+d.authorityFile)
	}
	for ctx.Err() == nil {
		check := exec.CommandContext(ctx, "xdpyinfo", "-display", d.DisplayID)
		check.Env = append(os.Environ(), environment...)
		if err := check.Run(); err == nil {
			d.wmProcess, d.WindowManager, d.Titlebar = startWindowManagerWithMetadata(d.DisplayID, d.privateDir, environment)
			setDesktopBackground(d.DisplayID, environment...)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("Xvfb did not become ready on %s within 5s", d.DisplayID)
}

// WindowManagerInfo returns the recorded WM name and titlebar capability for a
// display. Empty values mean no manager started.
func (m *XvfbDisplayManager) WindowManagerInfo(display string) WindowManagerMetadata {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.metadata[display]
}

// CreateDisplay starts Xvfb on an available display number, launches a
// lightweight window manager (best-effort), and waits for the display to
// be ready. The returned cleanup function stops the WM, then Xvfb.
func (m *XvfbDisplayManager) CreateDisplay(width, height int) (string, func(), error) {
	md, err := m.CreateManagedDisplay(width, height)
	if err != nil {
		return "", nil, err
	}
	return md.DisplayID, md.Stop, nil
}

// wmCandidates lists window managers to try, in preference order.
// Each entry is a command with arguments suitable for headless use.
var wmCandidates = []struct {
	name string
	args []string
}{
	{"openbox", []string{"--sm-disable"}},
	{"matchbox-window-manager", []string{"-use_titlebar", "no"}},
}

// startWindowManager attempts to launch a lightweight window manager on
// the given display. Returns the process handle (for cleanup) or nil if
// no suitable WM was found.
func startWindowManager(display string) *os.Process {
	proc, _, _ := startWindowManagerWithMetadata(display, "", []string{"DISPLAY=" + display})
	return proc
}

func startWindowManagerWithMetadata(display, privateDir string, environment []string) (*os.Process, string, bool) {
	configDir := privateDir
	if configDir == "" {
		configDir = os.TempDir()
	}
	for _, wm := range wmCandidates {
		wmPath, err := exec.LookPath(wm.name)
		if err != nil {
			continue
		}
		args := append([]string(nil), wm.args...)
		if wm.name == "openbox" {
			configPath := filepath.Join(configDir, "vrooli-openbox-"+strings.TrimPrefix(display, ":")+".xml")
			config := recordingOpenboxConfig()
			if writeErr := os.WriteFile(configPath, []byte(config), 0o600); writeErr == nil {
				themeRoot := filepath.Join(configDir, "vrooli-openbox-theme-"+strings.TrimPrefix(display, ":"))
				themeDir := filepath.Join(themeRoot, "themes", "VrooliEvidence", "openbox-3")
				if mkdirErr := os.MkdirAll(themeDir, 0o700); mkdirErr == nil {
					_ = os.WriteFile(filepath.Join(themeDir, "themerc"), []byte(recordingOpenboxTheme()), 0o600)
				}
				args = append([]string{"--config-file", configPath}, args...)
				defer os.Remove(configPath)
				defer os.RemoveAll(themeRoot)
				wmOverlay := append(envkit.Env(nil), environment...)
				wmOverlay = append(wmOverlay, "XDG_DATA_HOME="+themeRoot)
				wmCmd := exec.Command(wmPath, args...)
				wmCmd.Env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, wmOverlay)
				if err := wmCmd.Start(); err != nil {
					continue
				}
				time.Sleep(200 * time.Millisecond)
				return wmCmd.Process, wm.name, true
			}
		}

		wmCmd := exec.Command(wmPath, args...)
		wmCmd.Env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, envkit.Env(environment))
		if err := wmCmd.Start(); err != nil {
			slog.Warn("window manager failed to start",
				"wm", wm.name, "display", display, "error", err.Error())
			continue
		}

		// Give the WM a moment to initialize.
		time.Sleep(200 * time.Millisecond)

		slog.Info("window manager started",
			"wm", wm.name, "display", display, "pid", wmCmd.Process.Pid)
		return wmCmd.Process, wm.name, wm.name == "openbox"
	}

	slog.Warn("no window manager found; Electron may render with artifacts",
		"display", display,
		"tried", func() []string {
			names := make([]string, len(wmCandidates))
			for i, c := range wmCandidates {
				names[i] = c.name
			}
			return names
		}())
	return nil, "", false
}

func recordingOpenboxConfig() string {
	return `<?xml version="1.0" encoding="UTF-8"?><openbox_config><theme><name>VrooliEvidence</name><titleLayout>NLIMC</titleLayout><font place="ActiveWindow"><name>DejaVu Sans</name><size>12</size><weight>Bold</weight><slant>Normal</slant></font><font place="InactiveWindow"><name>DejaVu Sans</name><size>12</size><weight>Bold</weight><slant>Normal</slant></font></theme><desktops><number>1</number></desktops></openbox_config>`
}

func recordingOpenboxTheme() string {
	return "window.active.title.bg: flat solid\nwindow.active.title.bg.color: #18375a\nwindow.active.label.bg: parentrelative\nwindow.active.label.text.color: #ffffff\nwindow.inactive.title.bg: flat solid\nwindow.inactive.title.bg.color: #242424\nwindow.inactive.label.bg: parentrelative\nwindow.inactive.label.text.color: #ffffff\nwindow.active.button.*.bg: parentrelative\nwindow.active.button.*.image.color: #ffffff\nwindow.inactive.button.*.bg: parentrelative\nwindow.inactive.button.*.image.color: #ffffff\nborder.width: 1\nwindow.active.border.color: #0b1726\nwindow.inactive.border.color: #111111\npadding.width: 3\npadding.height: 3\n"
}

// setDesktopBackground replaces the default black X11 root window with a
// solid color so screen recordings have a pleasant background. Best-effort:
// if xsetroot is missing or fails, the display simply stays black.
func setDesktopBackground(display string, environment ...string) {
	xsetPath, err := exec.LookPath("xsetroot")
	if err != nil {
		return
	}

	cmd := exec.Command(xsetPath, "-solid", "#1e293b", "-display", display)
	cmd.Env = append(os.Environ(), environment...)
	if err := cmd.Run(); err != nil {
		slog.Warn("failed to set desktop background",
			"display", display, "error", err.Error())
	} else {
		slog.Info("desktop background set",
			"display", display, "color", "#1e293b")
	}
}

// systemDisplayManager returns the current DISPLAY on non-Linux platforms.
type systemDisplayManager struct{}

func (m *systemDisplayManager) CreateDisplay(width, height int) (string, func(), error) {
	// On macOS / Windows, there's no Xvfb — return a stub display.
	return ":0", func() {}, nil
}

func (m *systemDisplayManager) CreateManagedDisplay(width, height int) (*ManagedDisplay, error) {
	return &ManagedDisplay{
		DisplayID: ":0",
		Width:     width,
		Height:    height,
	}, nil
}

// ParseDisplayNumber extracts the numeric display ID from a string like ":99".
func ParseDisplayNumber(display string) (int, error) {
	s := strings.TrimPrefix(display, ":")
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid display number %q: %w", display, err)
	}
	return n, nil
}
