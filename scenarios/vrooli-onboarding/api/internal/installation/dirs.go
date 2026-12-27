package installation

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/config"
)

func StateDir(ctx context.Context) (string, error) {
	if StateRoots != nil {
		return StateRoots.Pick(ctx, storage.ClassState)
	}
	roots, err := ResolveRoots()
	return roots.StateRoot, err
}

// AgentStateDir is where the part of Vrooli Bridge that runs here keeps what it
// knows. Without a home it is a place that does not exist.
func AgentStateDir() string {
	home, err := config.HomeDir()
	if err != nil {
		return filepath.Join(os.DevNull, "none")
	}
	return nodestate.DefaultStateDir(runtime.GOOS, home, os.Getenv)
}
