// Package doors is how this program reaches the rest of Vrooli on this computer: the
// control plane, the installed vrooli and Vrooli Bridge. A test puts its own there.
package doors

import (
	"context"
	"os/exec"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

// ControlPlane is what this program asks of the control plane, which alone
// starts and stops things.
type ControlPlane interface {
	library.ControlPlane
	SetMode(ctx context.Context, app string, mode operatorstate.Mode) error
	ClearMode(ctx context.Context, app string) error
	SetEngine(ctx context.Context, engine string, on bool) error
	RemoveEngine(ctx context.Context, engine string) error
}

// OpenControlPlane is a variable so that a test can put a small computer here.
var OpenControlPlane = func(root, home string) ControlPlane { return controlplane.Open(root, home) }

// Rules plans and stores the settings that are about no single app.
type Rules interface {
	library.Rules
	Set(ctx context.Context, rule, value string) error
}

// OpenRules answers nil while nothing owns house rules. Setup does, once it is here.
var OpenRules = func() Rules { return nil }

func Open() (ControlPlane, installation.Roots, string) {
	roots, _ := installation.ResolveRoots()
	home, _ := config.HomeDir()
	if roots.RepoRoot == "" && roots.CatalogRoot != "" {
		return desktop{root: roots.CatalogRoot, home: home, supervisor: DesktopRuntime()}, roots, home
	}
	return OpenControlPlane(roots.RepoRoot, home), roots, home
}

// Engine and Packages are how the engine reaches the control
// plane. Tests put a fake here.
var (
	ResourceHealth = func(ctx context.Context) (map[string]controlplane.ResourceHealth, error) {
		return Whole().ResourceHealth(ctx)
	}
	Engine   = func() ControlPlane { door, _, _ := Open(); return door }
	Packages = packageOperator
)

var (
	Command  = exec.CommandContext
	LookPath = exec.LookPath
)

func House() *house.Store {
	return &house.Store{Dir: installation.StateDir, Now: installation.Now}
}

// Whole is the control plane of this computer with everything it can do.
func Whole() *controlplane.Door {
	roots, _ := installation.ResolveRoots()
	home, _ := config.HomeDir()
	return controlplane.Open(roots.RepoRoot, home)
}
