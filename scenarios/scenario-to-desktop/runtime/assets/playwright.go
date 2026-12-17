package assets

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/ports"
)

type PlaywrightConfig struct {
	BundlePath string
	FS         infra.FileSystem
	Ports      ports.Allocator
}

const (
	PackageDir   = browserclosure.BrowserRoot
	DriverPort   = "playwright_driver"
	DriverScript = browserclosure.Entry
	DriverDir    = browserclosure.BrowserRoot + "/" + browserclosure.DriverDir
	BrowserDir   = browserclosure.BrowserRoot + "/" + browserclosure.RuntimeDir
)

// ApplyPlaywrightConventions binds a supervised browser to its private port
// and packaged files, without consulting a system browser or user cache.
func ApplyPlaywrightConventions(cfg PlaywrightConfig, svc manifest.Service, env map[string]string) error {
	if !ServiceUsesPlaywright(svc) {
		return nil
	}
	if svc.Env["PLAYWRIGHT_DRIVER_DIR"] == "" && env["PLAYWRIGHT_BROWSERS_PATH"] == "" {
		return validateExplicitExecutable(cfg, svc, env)
	}
	if cfg.Ports == nil {
		return fmt.Errorf("missing packaged driver port allocator for %s", svc.ID)
	}
	port, err := cfg.Ports.Resolve(svc.ID, DriverPort)
	if err != nil || port <= 0 || port > 65535 || strconv.Itoa(port) == env["API_PORT"] {
		return fmt.Errorf("dedicated browser driver port missing for %s", svc.ID)
	}
	if declared := env["PLAYWRIGHT_DRIVER_PORT"]; declared != "" && declared != strconv.Itoa(port) {
		return fmt.Errorf("browser driver port conflicts with allocation for %s", svc.ID)
	}
	launch, err := inspectPackage(cfg.BundlePath, svc, env)
	if err != nil {
		return err
	}
	env["PLAYWRIGHT_DRIVER_PORT"] = strconv.Itoa(port)
	env["PLAYWRIGHT_DRIVER_DIR"] = launch.Driver
	env["PLAYWRIGHT_DRIVER_SCRIPT"] = DriverScript
	env["PLAYWRIGHT_BROWSERS_PATH"] = launch.Root
	env["PLAYWRIGHT_NODE_PATH"] = launch.Interpreter
	env["BROWSER_EXECUTABLE_PATH"] = launch.Executable
	return nil
}

// Both packaging and launch check the exact tree. Reject conflicts before
// mutating the process environment. The scenario verifies its compiled pin.
func inspectPackage(root string, svc manifest.Service, env map[string]string) (browserclosure.Launch, error) {
	var empty browserclosure.Launch
	prefix := ""
	if owner, _, embedded := strings.Cut(svc.ID, "--"); embedded {
		if !filepath.IsLocal(owner) || owner == "." || strings.ContainsAny(owner, `/\`) {
			return empty, fmt.Errorf("invalid embedded browser owner %q", owner)
		}
		prefix = "peers/" + owner + "/"
	}
	if svc.Env["PLAYWRIGHT_DRIVER_DIR"] != prefix+DriverDir || svc.Env["PLAYWRIGHT_BROWSERS_PATH"] != prefix+BrowserDir ||
		env["PLAYWRIGHT_BROWSERS_PATH"] == "" || env["PLAYWRIGHT_DRIVER_URL"] != "" || svc.Env["PLAYWRIGHT_DRIVER_URL"] != "" {
		return empty, fmt.Errorf("incomplete or conflicting packaged driver configuration for %s", svc.ID)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return empty, err
	}
	packageDir := filepath.Join(abs, prefix+PackageDir)
	resolved, err := filepath.EvalSymlinks(packageDir)
	realRoot, rootErr := filepath.EvalSymlinks(abs)
	if err != nil || rootErr != nil || resolved != filepath.Join(realRoot, prefix+PackageDir) {
		return empty, fmt.Errorf("browser package missing or outside bundle for %s", svc.ID)
	}
	launch, err := browserclosure.VerifyRelease(packageDir, nil)
	if err != nil {
		return empty, err
	}
	for key, expected := range map[string]string{
		"PLAYWRIGHT_DRIVER_DIR": launch.Driver, "PLAYWRIGHT_BROWSERS_PATH": launch.Root,
		"BROWSER_EXECUTABLE_PATH": launch.Executable, "PLAYWRIGHT_NODE_PATH": launch.Interpreter,
	} {
		if declared := env[key]; declared != "" && manifest.ResolvePath(abs, declared) != expected {
			return empty, fmt.Errorf("%s conflicts with packaged release for %s", key, svc.ID)
		}
	}
	if script := env["PLAYWRIGHT_DRIVER_SCRIPT"]; script != "" && script != DriverScript {
		return empty, fmt.Errorf("conflicting packaged driver entry point for %s", svc.ID)
	}
	return launch, nil
}

func ValidateBrowserPayload(root string, svc manifest.Service, targets []string) error {
	for _, target := range targets {
		if target != browserclosure.HostPlatform() {
			return fmt.Errorf("browser payload for %s cannot serve %s", browserclosure.HostPlatform(), target)
		}
	}
	_, err := inspectPackage(root, svc, svc.Env)
	return err
}

func validateExplicitExecutable(cfg PlaywrightConfig, svc manifest.Service, env map[string]string) error {
	p := strings.TrimSpace(env["BROWSER_EXECUTABLE_PATH"])
	if p == "" {
		return fmt.Errorf("Playwright service %s requires PLAYWRIGHT_BROWSERS_PATH or an explicit BROWSER_EXECUTABLE_PATH", svc.ID)
	}
	p = manifest.ResolvePath(cfg.BundlePath, p)
	info, err := cfg.FS.Stat(p)
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0) {
		return fmt.Errorf("explicit browser executable missing for %s: %s", svc.ID, p)
	}
	env["BROWSER_EXECUTABLE_PATH"] = p
	return nil
}

func ServiceUsesPlaywright(svc manifest.Service) bool {
	if strings.Contains(strings.ToLower(svc.ID), "playwright") {
		return true
	}
	for k := range svc.Env {
		if k == "BROWSER_EXECUTABLE_PATH" || strings.HasPrefix(k, "PLAYWRIGHT_") {
			return true
		}
	}
	return false
}
