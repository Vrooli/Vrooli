package sidecar

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar/supervisor"

	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets/recording"
)

// Select only a managed executable. Chrome profiles, cookies and existing
// debugging endpoints are never a fallback for missing managed assets.
func managedBrowserPath(retained bool) (string, error) {
	if retained {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		dir, err := assets.VariantRoot(filepath.Dir(filepath.Dir(exe)), os.Getenv("VROOLI_VARIANT"))
		if err != nil {
			return "", err
		}
		return checkedBrowser(dir)
	}
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" || os.Getenv("BROWSER_EXECUTABLE_PATH") != "" {
		// The desktop runtime verifies its own payload before starting the API.
		return "", nil
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		// Other hosts use the exact binary revision selected by Playwright.
		return "", nil
	}
	root, err := assets.CacheRoot()
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		// A development machine may provision Playwright's own browser cache.
		return "", nil
	}
	return checkedBrowser(root)
}

// Playwright resolves FFmpeg independently of the selected Chrome executable.
// Bind its registry only in the child. The desktop API still needs its original
// runtime root to verify the browser and launch website checks.
func browserEnvironment(client *driver.Client, cfg supervisor.Config, retained *RetainedDriver, desktop bool) ([]string, error) {
	exe, err := managedBrowserPath(retained != nil)
	if err != nil {
		return nil, err
	}
	var env []string
	if exe != "" {
		env = append(env, "BROWSER_EXECUTABLE_PATH="+exe)
	}
	var registry string
	switch {
	case retained != nil:
		registry = filepath.Dir(retained.launch.Argv[2])
	case desktop:
		registry = filepath.Join(cfg.DriverDir, filepath.Dir(browserclosure.Entry))
	default:
		dir, err := recording.CacheDir()
		if err != nil || (exe == "" && os.Getenv("BROWSER_EXECUTABLE_PATH") == "") ||
			recording.CheckRevision(filepath.Join(cfg.DriverDir, "node_modules/playwright-core")) != nil ||
			recording.Verify(dir, false) != nil {
			// Preserve ordinary source browsing during a first install or
			// upgrade. Managed Chrome's sealed tree contains no encoder.
			client.SetVideoCheck(missingSourceVideo)
			if exe != "" {
				env = append(env, "PLAYWRIGHT_BROWSERS_PATH="+filepath.Dir(filepath.Dir(exe)))
			}
			return env, nil
		}
		registry = filepath.Dir(dir)
	}
	check := func() error {
		if err := recording.Verify(filepath.Join(registry, recording.Directory), desktop); err != nil {
			if retained == nil && !desktop {
				return missingSourceVideo()
			}
			return errors.New("browser video encoder failed verification. Restore the complete Device Control package")
		}
		return nil
	}
	if desktop || retained != nil {
		if err := check(); err != nil {
			return nil, err
		}
	}
	client.SetVideoCheck(check)
	return append(env, "PLAYWRIGHT_BROWSERS_PATH="+registry), nil
}

func missingSourceVideo() error {
	return errors.New("browser video unavailable. Run make -C scenarios/device-control verification-browser and restart Device Control")
}

func checkedBrowser(dir string) (string, error) {
	paths, err := assets.Verify(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(paths.Shell, assets.Executable), nil
}

// Validate the compiled release pin before allowing Node to load any code.
// Keep the result for the lifetime of this supervised driver.
func verifiedDesktopLaunch(cfg supervisor.Config) (browserclosure.Launch, error) {
	dir := os.Getenv("PLAYWRIGHT_BROWSERS_PATH")
	if !filepath.IsAbs(dir) {
		return browserclosure.Launch{}, errors.New("desktop browser path must be absolute")
	}
	launch, err := assets.DesktopLaunch(filepath.Dir(dir))
	if err != nil {
		return browserclosure.Launch{}, err
	}
	if launch.Root != dir || launch.Driver != cfg.DriverDir || launch.Interpreter != cfg.NodePath ||
		cfg.DriverScript != browserclosure.Entry ||
		launch.Executable != os.Getenv("BROWSER_EXECUTABLE_PATH") || os.Getenv(driver.PlaywrightDriverEnv) != "" {
		return browserclosure.Launch{}, errors.New("desktop driver disagrees with approved browser package")
	}
	if err := recording.Verify(filepath.Join(launch.Driver, filepath.Dir(browserclosure.Entry), recording.Directory), true); err != nil {
		return browserclosure.Launch{}, err
	}
	return launch, nil
}

// The supervisor can relaunch after a crash. Recheck the files before every
// exec and require the original release for sessions surviving a restart.
type desktopProcess struct {
	supervisor.Process
	config   supervisor.Config
	mu       sync.Mutex
	evidence browserclosure.Evidence
}

func (p *desktopProcess) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	launch, err := verifiedDesktopLaunch(p.config)
	if err != nil {
		return err
	}
	evidence := launch.Evidence()
	if p.evidence == (browserclosure.Evidence{}) {
		p.evidence = evidence
	} else if p.evidence != evidence {
		return errors.New("browser release changed during this session")
	}
	return p.Process.Start()
}
