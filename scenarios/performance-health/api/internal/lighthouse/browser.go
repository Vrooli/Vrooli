package lighthouse

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/vrooli/platform-go/chromesandbox"
)

// Scenario files configure rendering. They cannot choose the audit process,
// browser profile, debugging port, network routing or sandbox policy.
func browserFlags(input []string) ([]string, error) {
	flags := []string{"--headless"}
	for _, flag := range input {
		switch flag {
		case "--headless", "--no-sandbox":
			// Older scenario templates requested a sandbox opt-out. Ignore it.
		case "--headless=new":
			flags[0] = flag
		case "--disable-gpu", "--disable-dev-shm-usage", "--disable-background-networking", "--disable-quic":
			flags = append(flags, flag)
		default:
			return nil, fmt.Errorf("unsupported Lighthouse Chrome flag %q", flag)
		}
	}
	return flags, nil
}

// chrome-launcher always adds --disable-setuid-sandbox on Linux, even on
// systems that require the installed helper. Preserve its ephemeral profile,
// debugging flags and process lifetime. Pass only browser runtime variables.
const launchChrome = `#!/bin/sh
set -eu
for arg in "$@"; do
  shift
  case "$arg" in
    --disable-setuid-sandbox) continue ;;
    --no-sandbox*|--disable-namespace-sandbox*|--disable-seccomp-filter-sandbox*) exit 2 ;;
  esac
  set -- "$@" "$arg"
done
set -- "$PH_BROWSER" "$@"
if [ -n "$PH_SANDBOX" ]; then
  set -- "CHROME_DEVEL_SANDBOX=$PH_SANDBOX" "$@"
fi
exec /usr/bin/env -i PATH=/usr/bin:/bin HOME="$PH_HOME" LANG="${LANG:-C.UTF-8}" "$@"
`

func configureBrowser(cmd *exec.Cmd, tmp string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	browser := os.Getenv("CHROME_PATH")
	if browser == "" {
		for _, name := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser"} {
			if path, err := exec.LookPath(name); err == nil {
				browser = path
				break
			}
		}
	}
	info, err := os.Stat(browser)
	if err != nil || !filepath.IsAbs(browser) || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return errors.New("Lighthouse requires an installed Chrome or an absolute CHROME_PATH")
	}
	launcher := filepath.Join(tmp, "chrome")
	if err := os.WriteFile(launcher, []byte(launchChrome), 0o700); err != nil {
		return err
	}
	cmd.Env = append(cmd.Environ(), "CHROME_PATH="+launcher, "LIGHTHOUSE_CHROMIUM_PATH=", "PH_BROWSER="+browser,
		"PH_HOME="+tmp, "PH_SANDBOX="+chromesandbox.Helper())
	return nil
}
