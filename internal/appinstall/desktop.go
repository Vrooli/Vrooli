package appinstall

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/internal/scenario"
)

// DesktopRuntime is the installed, per-user supervisor. It has no terminal,
// interpreter, host service or ambient CLI fallback.
type DesktopRuntime struct{}

var _ Runtime = DesktopRuntime{}

func (DesktopRuntime) Running(ctx context.Context, app string) (bool, error) {
	return discovery.DesktopAppRunning(ctx, app)
}

func (DesktopRuntime) Start(ctx context.Context, app, path string) error {
	return discovery.StartDesktopApp(ctx, app, path)
}

func (DesktopRuntime) Stop(ctx context.Context, app string) error {
	return discovery.StopDesktopApp(ctx, app)
}

// Private desktop packages contain no CLI. In particular adding and removing
// them must leave a separately installed user's commands alone.
func (DesktopRuntime) EnsureCommand(context.Context, string) error { return nil }
func (DesktopRuntime) RemoveCommand(context.Context, string) error { return nil }

func (DesktopRuntime) Missing(_ context.Context, raw []byte) ([]Need, error) {
	var m scenario.ServiceManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	var needs []Need
	for _, name := range m.Dependencies.RequiredCompanions() {
		needs = append(needs, Need{Name: name, Required: true})
	}
	return needs, nil
}

func (DesktopRuntime) Provide(_ context.Context, _ []byte, downloads []Need) error {
	if len(downloads) > 0 {
		return errors.New("this desktop runtime cannot install additional services")
	}
	return nil
}

func (d DesktopRuntime) Refusal(ctx context.Context, app string) (string, error) {
	if _, err := d.Running(ctx, app); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "The desktop service is unavailable. Reopen the app and try again.", nil
	}
	return "", nil
}
