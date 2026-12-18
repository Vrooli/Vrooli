package resources

import (
	"context"
	"encoding/json"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// A user-level desktop resource whose executable is its own resource adapter
// owns application lifecycle. Host-tool adapters around a separate upstream
// executable continue to report tool availability.
func hasDesktopSessionLifecycle(manifest ResourceManifest) bool {
	if manifest.Driver != manifestpkg.DriverExternalCLI || manifest.CLI == nil || !manifest.CLI.Enabled ||
		manifest.Binary != manifest.CLI.Command || manifest.CLI.Command != "resource-"+manifest.Name ||
		manifest.Privilege != "user" || manifest.Bundling != "host-required" {
		return false
	}
	target, ok := manifest.Deployment.Target("desktop", manifestpkg.CurrentPlatform(), "")
	return ok && target.Mode == "native-host-tool" && target.Support != "unsupported"
}

// The application CLI can observe the interactive session. A version probe
// would only show that the launcher was present, even with Studio closed.
func desktopSessionStatus(ctx context.Context, controller *Controller, item Resource) (Status, error) {
	status := Status{Resource: item, StatusCode: StatusCodeOK}
	cmd, err := controller.commandForResourceContext(ctx, item.Name, "status", "--json")
	if err != nil {
		status.StatusCode = StatusCodeUnavailable
		status.Message = "desktop resource CLI unavailable"
		status.ProbeError = err.Error()
		return status, nil
	}
	output, err := cmd.Output()
	if err != nil {
		status.StatusCode = StatusCodeCommandError
		status.Message = "desktop session probe failed"
		status.ProbeError = err.Error()
		if ctx.Err() == context.DeadlineExceeded {
			status.StatusCode = StatusCodeTimeout
			status.Message = "desktop session probe timed out"
		}
		return status, nil
	}
	var observation struct {
		Installed *bool  `json:"installed"`
		Running   *bool  `json:"running"`
		Healthy   *bool  `json:"healthy"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(output, &observation); err != nil ||
		observation.Installed == nil || observation.Running == nil || observation.Healthy == nil || observation.Message == "" ||
		(*observation.Healthy && (!*observation.Installed || !*observation.Running)) {
		status.StatusCode = StatusCodeInvalidStatusPayload
		status.Message = "desktop session probe emitted an invalid observation"
		if err != nil {
			status.ProbeError = err.Error()
		}
		return status, nil
	}
	status.Installed = *observation.Installed
	status.Running = *observation.Running
	status.Healthy = observation.Healthy
	status.Message = observation.Message
	status.Raw = json.RawMessage(output)
	status.Health = scenarioruntime.HealthStatusUnhealthy
	if *observation.Healthy {
		status.Health = scenarioruntime.HealthStatusHealthy
	}
	return status, nil
}
