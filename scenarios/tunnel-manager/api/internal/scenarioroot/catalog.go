package scenarioroot

import (
	"context"
	"io/fs"
	"strings"
)

type App struct {
	Scenario, Name, Category string
	LocalPort                int32
}

// Apps reads declarations, so stopping a scenario doesn't remove it from
// the picker. A broken manifest must not hide other apps or existing routes.
func (r *Resolver) Apps(ctx context.Context) ([]App, error) {
	if r != nil && r.desktop != nil {
		return r.desktopApps(ctx)
	}
	root, err := r.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var apps []App
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		svc, err := r.readService(root, entry.Name())
		if err != nil || (svc.UIPort == 0 && !svc.Ranged) {
			continue
		}
		apps = append(apps, App{Scenario: entry.Name(), Name: svc.Name, Category: svc.Category, LocalPort: int32(svc.UIPort)})
	}
	return apps, nil
}
