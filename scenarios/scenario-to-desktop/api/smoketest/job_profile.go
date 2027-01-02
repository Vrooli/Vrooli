package smoketest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func validJobID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\:\x00")
}

// Reserve the root before scheduling cleanup. Existing directories, including
// those left by another process with this run ID, never belong to this launch.
func createJobRoot(id string) (string, error) {
	if !validJobID(id) {
		return "", fmt.Errorf("invalid desktop validation identifier")
	}
	root := smokeUserDataDirPath(id, "", nil)
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("desktop validation requires an absolute temporary directory")
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		return "", err
	}
	return root, nil
}

func profileHome(profile string) string {
	return filepath.Join(profile, "home")
}

// Prepare both cold profiles before executing either process. A warm
// measurement intentionally shares a profile between the two launches.
func prepareProfileHomes(id string, status *Status) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	for _, stage := range []string{"protocol", "demo"} {
		home := profileHome(smokeUserDataDirPath(id, stage, status))
		if err := os.MkdirAll(filepath.Join(home, "run"), 0o700); err != nil {
			return err
		}
	}
	return nil
}

func appendProfileEnvironment(env []string, id, stage string, status *Status) []string {
	if runtime.GOOS != "linux" {
		return env
	}
	home := profileHome(smokeUserDataDirPath(id, stage, status))
	return append(env,
		"TMPDIR="+smokeUserDataDirPath(id, "", nil),
		"HOME="+home,
		"XDG_RUNTIME_DIR="+filepath.Join(home, "run"),
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
		"XDG_DATA_HOME="+filepath.Join(home, "data"),
		"XDG_STATE_HOME="+filepath.Join(home, "state"),
	)
}
