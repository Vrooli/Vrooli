package sidecar

import (
	"context"
	"fmt"
	"os"

	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar/supervisor"
)

// RetainedDriver is the launch selected by the lifecycle owner for this API.
type RetainedDriver struct {
	launch           lifecycle.RetainedSidecarLaunch
	releaseID        string
	startOperationID string
}

func LoadRetainedDriver() (*RetainedDriver, error) {
	launch, retained, err := lifecycle.ReadRetainedSidecar("playwright-driver")
	if err != nil || !retained {
		return nil, err
	}
	for _, key := range []string{"NODE_OPTIONS", "NODE_PATH"} {
		if os.Getenv(key) != "" {
			return nil, fmt.Errorf("retained Playwright driver cannot use %s", key)
		}
	}
	return &RetainedDriver{
		launch:           launch,
		releaseID:        os.Getenv("VROOLI_RUNTIME_RELEASE_ID"),
		startOperationID: os.Getenv("VROOLI_START_OPERATION_ID"),
	}, nil
}

func (r *RetainedDriver) validateConfig(cfg supervisor.Config, endpoint string) error {
	if !cfg.Enabled {
		return fmt.Errorf("retained Playwright driver requires API supervision")
	}
	if endpoint != fmt.Sprintf("http://127.0.0.1:%d", cfg.DriverPort) {
		return fmt.Errorf("retained Playwright driver requires the supervised loopback endpoint on port %d", cfg.DriverPort)
	}
	return nil
}

func (r *RetainedDriver) checkHealth(ctx context.Context, process supervisor.Process, client *driver.Client) error {
	exit := process.ExitChan()
	if exit == nil || !process.Running() {
		return fmt.Errorf("retained Playwright driver process is unavailable")
	}
	if err := client.HealthForRelease(ctx, r.releaseID, r.startOperationID); err != nil {
		return err
	}
	select {
	case <-exit:
		return fmt.Errorf("retained Playwright driver exited during its readiness check")
	default:
		return nil
	}
}
