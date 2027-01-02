package build

import (
	"context"
	"fmt"
	"time"
)

// NewBuildStatus creates the canonical initial owner record shared by the
// Connect API, orchestration pipeline, and candidate materializer. Callers may
// add their domain metadata before saving it.
func NewBuildStatus(buildID, scenarioName, desktopPath string, platforms []string, createdAt time.Time) *Status {
	status := &Status{
		BuildID:            buildID,
		ScenarioName:       scenarioName,
		Status:             "building",
		RequestedPlatforms: append([]string(nil), platforms...),
		OutputPath:         desktopPath,
		CreatedAt:          createdAt,
		PlatformResults:    make(map[string]*PlatformResult, len(platforms)),
		BuildLog:           []string{},
		ErrorLog:           []string{},
		Artifacts:          map[string]string{},
		Metadata:           map[string]interface{}{},
	}
	for _, platform := range platforms {
		status.PlatformResults[platform] = &PlatformResult{Platform: platform, Status: PlatformBuildPending}
	}
	return status
}

// ExecuteScenarioBuild runs one already-admitted scenario build and returns
// its owner-recorded terminal status. Callers create the status before this
// call so the build service can update it while the build is running.
func ExecuteScenarioBuild(ctx context.Context, service Service, store Store, buildID string, request ScenarioBuildRequest) (*Status, error) {
	if service == nil || store == nil || buildID == "" {
		return nil, fmt.Errorf("scenario build service, store, and build ID are required")
	}
	if _, ok := store.Get(buildID); !ok {
		return nil, fmt.Errorf("scenario build %q was not initialized in the owner store", buildID)
	}
	service.PerformScenarioDesktopBuild(ctx, buildID, request)
	status, ok := store.Get(buildID)
	if !ok || status == nil {
		return nil, fmt.Errorf("scenario build owner lost status for build %q", buildID)
	}
	return status, nil
}
