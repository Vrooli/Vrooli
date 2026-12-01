package lifecycle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// RetainedSidecarsEnv carries verified child launch commands to their owning
// component. The owner supplies the runtime environment and manages the child.
const RetainedSidecarsEnv = "VROOLI_RETAINED_SIDECARS"

type RetainedSidecarLaunch struct {
	Argv []string `json:"argv"`
	CWD  string   `json:"cwd"`
}

// ReadRetainedSidecar returns the named launch binding when running a retained
// release. A retained owner must fail startup if its binding is unavailable.
func ReadRetainedSidecar(name string) (RetainedSidecarLaunch, bool, error) {
	if os.Getenv("VROOLI_RUNTIME_RELEASE_ID") == "" {
		return RetainedSidecarLaunch{}, false, nil
	}
	var launches map[string]RetainedSidecarLaunch
	if err := json.Unmarshal([]byte(os.Getenv(RetainedSidecarsEnv)), &launches); err != nil {
		return RetainedSidecarLaunch{}, true, fmt.Errorf("decode retained sidecar launch bindings: %w", err)
	}
	launch, ok := launches[name]
	if !ok {
		return RetainedSidecarLaunch{}, true, fmt.Errorf("retained sidecar %q is missing its launch binding", name)
	}
	if !filepath.IsAbs(launch.CWD) || len(launch.Argv) != 3 || !filepath.IsAbs(launch.Argv[0]) ||
		launch.Argv[1] != "--no-global-search-paths" || !filepath.IsAbs(launch.Argv[2]) {
		return RetainedSidecarLaunch{}, true, fmt.Errorf("retained sidecar %q has an invalid Node launch binding", name)
	}
	return launch, true, nil
}
