package paths

import (
	"context"
	"path/filepath"

	"github.com/sirupsen/logrus"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

const scenarioRoot = "device-control"

// BrowserRoots uses the serving pool's file leases for every artifact path.
// Custom ordinary paths never change the destination of a leased run.
type BrowserRoots struct {
	Routes     *filerouting.RoutedRoots
	Recordings string
	Captures   string
}

func (p BrowserRoots) directory(ctx context.Context, ordinary, folder string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !coredb.IsTestMode(ctx) && (ordinary != "" || p.Routes == nil) {
		return ordinary, nil
	}
	data, err := p.Routes.PickRequired(ctx, storage.ClassData)
	if err != nil {
		return "", err
	}
	return filepath.Join(data, folder), nil
}

// Root selects the execution writer's recording directory.
func (p BrowserRoots) Root(ctx context.Context) (string, error) {
	return p.directory(ctx, p.Recordings, "recordings")
}
func (p BrowserRoots) CapturesRoot(ctx context.Context) (string, error) {
	return p.directory(ctx, p.Captures, "captures")
}
func (p BrowserRoots) ProjectsRoot(ctx context.Context) (string, error) {
	return p.directory(ctx, "", "projects")
}
func (p BrowserRoots) RecordWrite(ctx context.Context) {
	if p.Routes != nil {
		p.Routes.RecordWrite(ctx)
	}
}

// ResolveRecordingsRoot returns an absolute path for storing recording assets.
func ResolveRecordingsRoot(log *logrus.Logger) string {
	return resolveScenarioDataRoot(log, "DEVICE_CONTROL_BROWSER_RECORDINGS_ROOT", "recordings", "recordings")
}

// ResolveSessionProfilesRoot returns an absolute path for storing persisted browser session profiles.
func ResolveSessionProfilesRoot(log *logrus.Logger) string {
	return resolveScenarioDataRoot(log, "DEVICE_CONTROL_BROWSER_SESSION_PROFILES_ROOT", "session profiles", "session-profiles")
}

func resolveScenarioStoragePath(rel string) string {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return ""
	}
	namespace, err := storage.ScenarioNamespace(scenarioRoot)
	if err != nil {
		return ""
	}
	path, err := resolver.Path(storage.Options{ScenarioID: namespace}, storage.ClassData, rel)
	if err != nil {
		return ""
	}
	return path
}
