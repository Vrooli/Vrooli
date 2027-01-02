package apppackage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/scenario"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// A desktop package has no build steps, system interpreter or silent
// provisioning. Keep other workloads on the managed runtime.
func desktopLaunch(app scenario.Scenario, target string) (component.DesktopLaunch, error) {
	var launch component.DesktopLaunch
	m := app.Manifest
	if needs := (StartRequest{App: app}).needs(); len(needs) > 0 {
		return launch, fmt.Errorf("a private desktop app cannot start required companions: %s", strings.Join(needs, ", "))
	}
	api, ui := m.Components["api"], m.Components["ui"]
	if len(m.Components) != 2 || api.Role != "api" || api.Build.Kind != "go_module" || !slices.Equal(api.Run.Argv, []string{"{{bin.api}}"}) ||
		api.Run.CWD != api.Build.Dir || len(api.Build.Outputs) != 0 || len(api.Run.Env) != 0 || len(api.Run.DependsOn) != 0 || api.Run.Condition != nil ||
		ui.Role != "ui" || ui.Build.Kind != "pnpm_vite" || m.Runtime.Node.Version != "" || len(m.Environment) != 0 || !filepath.IsLocal(ui.Build.Dir) ||
		m.Lifecycle.Health == nil {
		return launch, errors.New("private desktop requires a self-contained Go API, a health endpoint and a static UI")
	}
	files, err := lifecycle.BuiltFilesFor(app, "api", target)
	if err != nil {
		return launch, err
	}
	binary, err := filepath.Rel(app.Path, files[0].Output)
	if err != nil {
		return launch, err
	}
	launch = component.DesktopLaunch{SchemaVersion: 1, Binary: filepath.ToSlash(binary), UI: filepath.ToSlash(filepath.Join(ui.Build.Dir, "dist")), Health: m.Lifecycle.Health.Endpoints.API}
	if err := launch.Validate(target); err != nil {
		return launch, err
	}
	index, err := os.Lstat(filepath.Join(app.Path, filepath.FromSlash(launch.UI), "index.html"))
	if err != nil || !index.Mode().IsRegular() || index.Size() == 0 {
		return launch, errors.New("the app's static UI is not built")
	}
	return launch, nil
}
