package doors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

// DesktopRuntime is the same per-user supervisor for package trials, wake
// and status. Tests can supply an isolated runtime instead.
var DesktopRuntime = func() appinstall.Runtime { return appinstall.DesktopRuntime{} }

type desktop struct {
	root, home string
	supervisor appinstall.Runtime
}

func (d desktop) installed(id string) error {
	contract, _, err := appinstall.DesktopFiles(d.root)
	if err != nil {
		return library.ErrNoControl
	}
	location, err := contract.LocateApp(d.root, d.home, id)
	if err != nil || location.Origin != repocontract.AppAdded {
		return controlplane.ErrNotFound
	}
	return nil
}

// Apps answers with the requested mode even if a status probe fails. Only the
// supervisor may assert a running process.
func (d desktop) Apps(ctx context.Context) ([]controlplane.App, error) {
	settings, err := installation.LoadSettings(ctx)
	if err != nil {
		return nil, err
	}
	files, err := installation.AppsFor(d.root, settings)
	if err != nil {
		return nil, err
	}
	items := make([]controlplane.App, 0, len(files))
	for _, file := range files {
		items = append(items, controlplane.App{ID: file.Name, Locked: file.SystemRequired, Mode: file.Mode, State: controlplane.StateUnknown})
	}
	contract, _, err := appinstall.DesktopFiles(d.root)
	if err != nil {
		return items, nil // The app list can explain repair without a supervisor.
	}
	ids, err := contract.AppFolderNames(d.home)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		item := controlplane.App{ID: id, Mode: settings.AppMode(id), State: controlplane.StateUnknown}
		if item.Mode != "" {
			running, err := d.supervisor.Running(ctx, id)
			switch {
			case err != nil:
				item.Trouble = "The desktop service did not answer. Reopen the app and try again."
			case running:
				item.State = controlplane.StateRunning
			case item.Mode == operatorstate.ModeWhenNeeded:
				item.State = controlplane.StateAsleep
			default:
				item.State = controlplane.StateStopped
			}
		}
		items = append(items, item)
	}
	return items, nil
}

func (d desktop) Wake(ctx context.Context, id string) (controlplane.Woken, error) {
	if err := d.installed(id); err != nil {
		return controlplane.Woken{}, err
	}
	settings, err := installation.LoadSettings(ctx)
	if err != nil {
		return controlplane.Woken{}, err
	}
	switch settings.AppMode(id) {
	case operatorstate.ModePutAway:
		return controlplane.Woken{}, controlplane.ErrPutAway
	case operatorstate.ModeWhenNeeded:
	default:
		return controlplane.Woken{}, errors.New("finish setting up this app before opening it")
	}
	if err := d.supervisor.Start(ctx, id, ""); err != nil {
		return controlplane.Woken{}, fmt.Errorf("open the installed app: %w", err)
	}
	return controlplane.Woken{App: id, State: controlplane.StateRunning}, nil
}

func (d desktop) Engines(context.Context) ([]controlplane.Engine, error) { return nil, nil }
func (d desktop) SetEngine(context.Context, string, bool) error          { return library.ErrNoControl }
func (d desktop) RemoveEngine(context.Context, string) error             { return library.ErrNoControl }

func (d desktop) SetMode(ctx context.Context, id string, mode operatorstate.Mode) error {
	if err := d.installed(id); err != nil {
		return err
	}
	if mode != operatorstate.ModeWhenNeeded && mode != operatorstate.ModePutAway {
		return errors.New("this desktop runs apps when you open them. Choose on demand or put the app away")
	}
	if err := saveMode(ctx, id, mode); err != nil {
		return err
	}
	if mode == operatorstate.ModePutAway {
		return d.supervisor.Stop(ctx, id)
	}
	return nil
}

func (d desktop) ClearMode(ctx context.Context, id string) error {
	if !repocontract.IsScenarioSlug(id) {
		return controlplane.ErrNotFound
	}
	if err := saveMode(ctx, id, ""); err != nil {
		return err
	}
	if err := d.installed(id); err != nil {
		return err
	}
	return d.supervisor.Stop(ctx, id)
}

func saveMode(ctx context.Context, id string, mode operatorstate.Mode) error {
	store := installation.SettingsStore()
	current, err := store.Load(ctx)
	if err != nil || current.AppMode(id) == mode {
		return err
	}
	var choice any
	if mode != "" {
		choice = map[string]any{"mode": mode}
	}
	patch, err := json.Marshal(map[string]any{"apps": map[string]any{id: choice}})
	if err != nil {
		return err
	}
	_, err = store.ApplyAtRevisionValidated(ctx, operatorstate.Revision(current), patch, installation.Validate)
	return err
}

// packageOperator never tries a host CLI from an installed desktop. Keep
// manifest inspection and repair usable when the package authority is missing.
func packageOperator() appinstall.Operator {
	roots, err := installation.ResolveRoots()
	if err != nil {
		return unavailablePackages{}
	}
	if roots.RepoRoot == "" {
		_, _, home := Open()
		client, err := appinstall.Open(appinstall.Options{Root: roots.CatalogRoot, Home: home, Bundled: true, Runtime: DesktopRuntime()})
		if err != nil {
			return unavailablePackages{}
		}
		return client
	}
	return appinstall.CLI{Binary: "vrooli"}
}

type unavailablePackages struct{}

const repairDesktop = "The verified app list is missing from this installation. Repair or update it to add apps."

func (unavailablePackages) Refresh(context.Context) (appinstall.SiteStatus, error) {
	return appinstall.SiteStatus{RefusedReason: repairDesktop}, errors.New(repairDesktop)
}
func (unavailablePackages) Plan(_ context.Context, wish appinstall.Wish) (appinstall.Plan, error) {
	return appinstall.Plan{Wish: wish, Blocked: repairDesktop}, nil
}
func (unavailablePackages) Apply(context.Context, appinstall.Wish, string, func(appinstall.Progress)) (appinstall.Outcome, error) {
	return appinstall.Outcome{}, errors.New(repairDesktop)
}
