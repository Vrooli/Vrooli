package scenarioroot

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/discovery"
)

// NewDesktop never consults a checkout or caches a previous runtime's ports.
func NewDesktop() *Resolver {
	return &Resolver{desktop: discovery.NewResolver(discovery.ResolverConfig{NoCLI: true, CacheTTL: -1, NegativeCacheTTL: -1}), initErr: errors.New("desktop apps have no repository scenarios directory")}
}

func (r *Resolver) desktopService(ctx context.Context, scenario string) (Service, error) {
	if os.Getenv("VROOLI_DESKTOP_MODE") != "true" {
		return Service{}, errors.New("desktop runtime unavailable")
	}
	port, err := r.desktop.ResolveScenarioPort(ctx, scenario, discovery.UIPortKey)
	if err != nil {
		return Service{}, err
	}
	if port < 1 || port > 65535 {
		return Service{}, errors.New("invalid desktop UI port")
	}
	return Service{Name: scenario, UIPort: uint16(port)}, nil
}

// Bundle IDs supply candidates only. The runtime resolves each UI, including
// peer version selection. One unavailable peer must not hide other apps.
func (r *Resolver) desktopApps(ctx context.Context) ([]App, error) {
	root := os.Getenv("BUNDLE_ROOT")
	if !filepath.IsAbs(root) {
		return nil, errors.New("missing desktop bundle root")
	}
	bundleRoot, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer bundleRoot.Close()
	data, err := bundleRoot.ReadFile("bundle.json")
	if err != nil {
		return nil, err
	}
	var bundle struct {
		App      struct{ Scenario, Name string }
		Services []struct{ ID, Type string }
	}
	if err := json.Unmarshal(data, &bundle); err != nil {
		return nil, err
	}
	var apps []App
	seen := map[string]bool{"": true, "tunnel-manager": true, "scenario-authenticator": true}
	for _, svc := range bundle.Services {
		if svc.Type != "ui-bundle" {
			continue
		}
		name, _, peer := strings.Cut(svc.ID, "--")
		if !peer {
			name = bundle.App.Scenario
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		ui, err := r.desktopService(ctx, name)
		if err == nil {
			label := name
			if !peer && strings.TrimSpace(bundle.App.Name) != "" {
				label = bundle.App.Name
			}
			apps = append(apps, App{Scenario: name, Name: label, LocalPort: int32(ui.UIPort)})
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return apps, nil
}
