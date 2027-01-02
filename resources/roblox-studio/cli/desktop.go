package main

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type status struct {
	Installed    bool   `json:"installed"`
	Running      bool   `json:"running"`
	Healthy      bool   `json:"healthy"`
	Message      string `json:"message"`
	Prefix       string `json:"prefix"`
	Version      string `json:"version,omitempty"`
	Display      string `json:"display,omitempty"`
	DesktopReady bool   `json:"desktop_ready"`
	WindowTitle  string `json:"window_title,omitempty"`
}

type window struct {
	id    string
	title string
}

//go:embed close_window.py
var closeWindowScript string

func requestWindowClose(id string) error {
	if _, err := exec.LookPath("wmctrl"); err == nil {
		_, err = xCommand("wmctrl", "-ic", id)
		return err
	}
	_, err := xCommand("python3", "-c", closeWindowScript, id)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) != 0 {
		return fmt.Errorf("send _NET_CLOSE_WINDOW: %s: %w", strings.TrimSpace(string(exitErr.Stderr)), err)
	}
	return err
}

func checkDesktop() error {
	display := os.Getenv("DISPLAY")
	if !strings.HasPrefix(display, ":") && !strings.HasPrefix(display, "unix:") {
		return errors.New("a local X11 desktop is required; run from the logged-in desktop session with DISPLAY and XAUTHORITY")
	}
	for _, name := range []string{"xdpyinfo", "xdotool"} {
		if _, err := exec.LookPath(name); err != nil {
			return fmt.Errorf("the X11 desktop requires %s: %w", name, err)
		}
	}
	if _, err := xCommand("xdpyinfo", "-display", display); err != nil {
		return fmt.Errorf("cannot access X11 display %s; check the desktop session and XAUTHORITY: %w", display, err)
	}
	return nil
}

func xCommand(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return strings.TrimSpace(string(out)), err
}

func (s studio) studioPIDs() []string {
	prefix := s.prefix
	if resolved, err := filepath.EvalSymlinks(prefix); err == nil {
		prefix = resolved
	}
	return studioPIDsIn("/proc", prefix)
}

func studioPIDsIn(procRoot, prefix string) []string {
	entries, _ := os.ReadDir(procRoot)
	var pids []string
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); !entry.IsDir() || err != nil {
			continue
		}
		root := filepath.Join(procRoot, entry.Name())
		loader, err := os.Readlink(filepath.Join(root, "exe"))
		if err != nil || !wineLoader(loader) {
			continue
		}
		if mapsStudioExecutable(filepath.Join(root, "maps"), prefix) {
			pids = append(pids, entry.Name())
		}
	}
	return pids
}

func wineLoader(path string) bool {
	switch filepath.Base(strings.TrimSuffix(path, " (deleted)")) {
	case "wine", "wine64", "wine-preloader", "wine64-preloader":
		return true
	default:
		return false
	}
}

func mapsStudioExecutable(mapsPath, prefix string) bool {
	maps, err := os.Open(mapsPath)
	if err != nil {
		return false
	}
	defer maps.Close()
	scanner := bufio.NewScanner(maps)
	for scanner.Scan() {
		line := scanner.Text()
		start := strings.IndexByte(line, '/')
		if start == -1 {
			continue
		}
		path := strings.TrimSuffix(line[start:], " (deleted)")
		if strings.HasPrefix(path, filepath.Join(prefix, "drive_c", "users")+string(os.PathSeparator)) &&
			strings.EqualFold(filepath.Base(path), "RobloxStudioBeta.exe") {
			return true
		}
	}
	return false
}

func visibleWindows(pids []string) []window {
	var windows []window
	for _, pid := range pids {
		out, err := xCommand("xdotool", "search", "--onlyvisible", "--pid", pid)
		if err != nil {
			continue
		}
		for _, id := range strings.Fields(out) {
			owner, err := xCommand("xdotool", "getwindowpid", id)
			if err != nil || owner != pid {
				continue
			}
			title, err := xCommand("xdotool", "getwindowname", id)
			if err == nil && title != "" {
				windows = append(windows, window{id: id, title: title})
			}
		}
	}
	return windows
}

func assessWindows(windows []window) (title string, failed bool) {
	for _, w := range windows {
		lower := strings.ToLower(w.title)
		if strings.Contains(lower, "launch failed") || strings.Contains(lower, "roblox studio error") {
			return w.title, true
		}
		if strings.Contains(lower, "roblox studio") {
			title = w.title
		}
	}
	return title, false
}

func (s studio) status() status {
	exe, installErr := s.executable("RobloxStudioBeta.exe")
	pids := s.studioPIDs()
	desktopErr := checkDesktop()
	state := status{
		Installed:    installErr == nil,
		Running:      len(pids) != 0,
		Prefix:       s.prefix,
		Version:      exe.build,
		Display:      os.Getenv("DISPLAY"),
		DesktopReady: desktopErr == nil,
	}
	switch {
	case errors.Is(installErr, errIncompleteInstall):
		state.Message = installErr.Error()
	case !state.Installed:
		state.Message = "Roblox Studio is not installed in the managed Wine prefix"
	case !state.Running:
		state.Message = "Roblox Studio is installed and closed"
	case desktopErr != nil:
		state.Message = fmt.Sprintf("Roblox Studio is running, but the desktop could not be inspected (%v)", desktopErr)
	default:
		title, failed := assessWindows(visibleWindows(pids))
		state.WindowTitle = title
		state.Healthy = title != "" && !failed
		switch {
		case failed:
			state.Message = fmt.Sprintf("Roblox Studio reports a launch failure (%s)", title)
		case state.Healthy:
			state.Message = fmt.Sprintf("Roblox Studio window is open (%s)", title)
		default:
			state.Message = "Roblox Studio is running and has no recognized window on this display"
		}
	}
	return state
}

// requireHealthyStatus adapts the interactive desktop state to the process
// exit contract used by resource health checks. An installed but closed
// Studio window is not ready to accept desktop work.
func requireHealthyStatus(state status) error {
	if state.Healthy {
		return nil
	}
	if strings.TrimSpace(state.Message) == "" {
		return errors.New("Roblox Studio is not healthy on the current desktop")
	}
	return errors.New(state.Message)
}

func (s studio) start() error {
	exe, err := s.launchableStudio()
	if err != nil {
		return err
	}
	if len(s.studioPIDs()) == 0 {
		if err := s.launch(exe, os.O_TRUNC); err != nil {
			return err
		}
	}

	deadline := time.Now().Add(45 * time.Second)
	var visibleSince time.Time
	for time.Now().Before(deadline) {
		title, failed := assessWindows(visibleWindows(s.studioPIDs()))
		if failed {
			return fmt.Errorf("Studio reports %q; see resource-roblox-studio logs", title)
		}
		if title == "" {
			visibleSince = time.Time{}
		} else if visibleSince.IsZero() {
			visibleSince = time.Now()
		} else if time.Since(visibleSince) >= 2*time.Second {
			fmt.Printf("Roblox Studio window is open (%s)\n", title)
			return nil
		}
		time.Sleep(350 * time.Millisecond)
	}
	return errors.New("timed out waiting for a Roblox Studio window; see resource-roblox-studio status and logs")
}

func (s studio) launchableStudio() (installation, error) {
	if err := s.preflight(); err != nil {
		return installation{}, err
	}
	exe, err := s.executable("RobloxStudioBeta.exe")
	if err != nil {
		return installation{}, fmt.Errorf("%w; run resource-roblox-studio install", err)
	}
	return exe, nil
}

func (s studio) launch(exe installation, logMode int, args ...string) error {
	log, err := os.OpenFile(filepath.Join(s.root, "studio.log"), os.O_CREATE|os.O_WRONLY|logMode, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	wine := s.wineCommandWithArgs(exe.path, args...)
	return s.startWine(wine, log)
}

func (s studio) stop() error {
	pids := s.studioPIDs()
	if len(pids) == 0 {
		fmt.Println("Roblox Studio is already closed")
		return nil
	}
	if err := checkDesktop(); err != nil {
		return err
	}
	windows := visibleWindows(pids)
	if len(windows) == 0 {
		return errors.New("Roblox Studio is running without a closable window on this display")
	}
	for _, w := range windows {
		if err := requestWindowClose(w.id); err != nil {
			return fmt.Errorf("request close of window %q: %w", w.title, err)
		}
	}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if len(s.studioPIDs()) == 0 {
			fmt.Println("Roblox Studio is closed")
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("Roblox Studio remains open; check it for a dialog or unsaved work")
}
