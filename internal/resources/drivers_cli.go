package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
	harnesslifecycle "github.com/vrooli/vrooli/packages/harness-lifecycle"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const (
	driversCliLogs = "logs"
)

const (
	driversCliHealthChecksFailed = "health checks failed"
	driversCliCloudAPI           = "cloud-api"
	driversCliInstall            = "install"
	driversCliStatus             = "status"
	driversCliUninstall          = "uninstall"
)

const (
	driversCliParameterA = 10
)

const (
	driversCliParameterB = 16
)

type externalCLIDriver struct{}

func (externalCLIDriver) Name() string { return accelBridgeExternalCli }

type nativeCLIDriver struct{}

func (nativeCLIDriver) Name() string { return accelBridgeNativeCli }

func (d externalCLIDriver) Status(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, fast bool) (Status, error) {
	status := Status{
		Resource:   item,
		StatusCode: StatusCodeOK,
		Message:    "not installed",
	}
	if err := ensureSupportedPlatform(manifest); err != nil {
		status.StatusCode = StatusCodeUnsupportedPlatform
		status.Message = err.Error()
		status.ProbeError = err.Error()
		return status, nil
	}
	if hasDesktopSessionLifecycle(manifest) {
		return desktopSessionStatus(ctx, controller, item)
	}

	binary := externalCLIBinary(manifest)
	if _, err := lookPathCommandFn(binary); err != nil {
		status.StatusCode = StatusCodeUnavailable
		status.Message = fmt.Sprintf("%s is unavailable", binary)
		status.ProbeError = err.Error()
		return status, nil
	}
	if err := probeExternalCLICommand(ctx, controller, manifest); err != nil {
		status.StatusCode = StatusCodeUnavailable
		status.Message = fmt.Sprintf("%s is unavailable", binary)
		status.ProbeError = err.Error()
		healthy := false
		status.Healthy = &healthy
		status.Health = scenarioruntime.HealthStatusUnhealthy
		return status, nil
	}

	status.Installed = true
	status.Running = true
	healthy := true
	status.Healthy = &healthy
	status.Health = scenarioruntime.HealthStatusHealthy
	status.Message = "available"

	if fast {
		return status, nil
	}
	if len(manifest.HealthChecks) > 0 {
		health, err := controller.runResourceHealthChecks(ctx, manifest)
		if err != nil {
			status.StatusCode = StatusCodeCommandError
			status.Message = driversCliHealthChecksFailed
			status.ProbeError = err.Error()
			return status, nil
		}
		status = applyHealthToStatus(status, health)
		if strings.TrimSpace(status.Message) == "" {
			if health.Healthy {
				status.Message = scenarioruntime.HealthStatusHealthy
			} else {
				status.Message = scenarioruntime.HealthStatusUnhealthy
			}
		}
	}

	return status, nil
}

func (d externalCLIDriver) Run(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, action string, args []string, stdout, stderr io.Writer) error {
	if err := ensureSupportedPlatform(manifest); err != nil {
		return &Error{
			Code:      ErrorCodeCommandUnavailable,
			Resource:  item.Name,
			Operation: action,
			Category:  "Platform",
			Err:       err,
		}
	}

	if hasDesktopSessionLifecycle(manifest) {
		switch action {
		case brokerTransportStart, brokerTransportRestart, brokerTransportStop, driversCliLogs, driversCliStatus:
			return controller.runResourceCommand(ctx, item.Name, action, args, stdout, stderr)
		case driversCliUninstall:
			if err := controller.runResourceCommand(ctx, item.Name, action, args, stdout, stderr); err != nil {
				return err
			}
			return uninstallNativeCLI(controller, manifest)
		}
	}
	switch action {
	case driversCliStatus:
		status, err := d.Status(ctx, controller, item, manifest, !slices.Contains(args, "--no-fast"))
		if err != nil {
			return err
		}
		if slices.Contains(args, "--format") && nextArgValue(args, "--format") == string(cliout.FormatJSON) {
			return json.NewEncoder(stdout).Encode(map[string]any{
				"installed": status.Installed,
				"running":   status.Running,
				"healthy":   status.Healthy,
				"health":    status.Health,
				"message":   status.Message,
			})
		}
		_, err = fmt.Fprintf(stdout, "%s: %s\n", item.Name, status.Message)
		return err
	case driversCliInstall:
		return runInstallCommand(ctx, controller, manifest)
	case brokerTransportStart, brokerTransportRestart:
		status, err := d.Status(ctx, controller, item, manifest, false)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if status.Running && status.Healthy != nil && *status.Healthy {
			_, err := fmt.Fprintf(stdout, "%s does not require a managed start step\n", item.Name)
			return err
		}
		if usesManagedDiscoveredProvider(manifest) {
			return &Error{
				Code:      ErrorCodeCommandUnavailable,
				Resource:  item.Name,
				Operation: action,
				Category:  "Provider",
				Err:       fmt.Errorf("managed-discovered provider will not install or adopt an unverified host tool; run explicit install or select a Vrooli-managed fallback"),
			}
		}
		return runInstallCommand(ctx, controller, manifest)
	case brokerTransportStop:
		_, err := fmt.Fprintf(stdout, "%s does not run as a managed background service\n", item.Name)
		return err
	case driversCliUninstall:
		if _, err := cliutil.CodingAgentBinary(manifest.Name); err == nil {
			return harnesslifecycle.Uninstall(ctx, controller.Root, manifest.Name)
		}
		return uninstallNativeCLI(controller, manifest)
	case driversCliLogs:
		if manifest.Capabilities.SupportsLogs {
			candidates := managedLogCandidates(controller, manifest)
			if len(candidates) > 0 {
				_, err := fmt.Fprintf(stdout, "%s managed logs may be available under:\n- %s\n", item.Name, strings.Join(candidates, "\n- "))
				return err
			}
		}
		_, err := fmt.Fprintf(stdout, "%s does not expose managed logs through the resource control plane\n", item.Name)
		return err
	default:
		return &Error{
			Code:      ErrorCodeCommandUnavailable,
			Resource:  item.Name,
			Operation: action,
			Category:  "Driver",
			Err:       fmt.Errorf("action %q is not supported by driver %q", action, d.Name()),
		}
	}
}

func usesManagedDiscoveredProvider(manifest ResourceManifest) bool {
	if manifest.ProviderPolicy == nil {
		return false
	}
	mode, err := manifest.ProviderPolicy.ResolveProvider(resourcedeployment.ProviderRequest{})
	return err == nil && mode == resourcedeployment.ProviderManagedDiscovered
}

func (d nativeCLIDriver) Status(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, fast bool) (Status, error) {
	if manifest.ManagedService != nil && len(manifest.ManagedService.DataArtifacts) > 0 {
		fast = false
	}
	return externalCLIDriver{}.Status(ctx, controller, item, manifest, fast)
}

func (d nativeCLIDriver) Run(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, action string, args []string, stdout, stderr io.Writer) error {
	if action == brokerTransportStart || action == brokerTransportRestart {
		status, err := d.Status(ctx, controller, item, manifest, false)
		if err != nil {
			return err
		}
		if status.Healthy == nil || !*status.Healthy {
			message := status.Message
			if strings.TrimSpace(status.ProbeError) != "" {
				message += ": " + status.ProbeError
			}
			if strings.TrimSpace(message) == "" {
				message = "readiness check failed"
			}
			return &Error{Code: ErrorCodeCommandUnavailable, Resource: item.Name, Operation: action, Category: "Readiness", Err: fmt.Errorf("%s: %s", item.Name, message)}
		}
		if err := gateAcceleratorReadiness(ctx, manifest, stderr); err != nil {
			return err
		}
		if err := (externalCLIDriver{}).Run(ctx, controller, item, manifest, action, args, stdout, stderr); err != nil {
			return err
		}

		if err := verifyStartedPlacement(ctx, controller, manifest, stderr); err != nil {
			return err
		}
		if err := recordQualificationObservation(controller.Root, manifest.Name); err != nil {
			_, _ = fmt.Fprintf(stderr, "warning: record portability qualification for %q: %s\n", manifest.Name, err)
		}
		return nil
	}
	return externalCLIDriver{}.Run(ctx, controller, item, manifest, action, args, stdout, stderr)
}

func probeExternalCLICommand(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	binary := strings.TrimSpace(externalCLIBinary(manifest))
	if binary == "" {
		return nil
	}
	args := append([]string(nil), manifest.VersionArgs...)
	if len(args) == 0 {
		return nil
	}

	cmd := shell.Command(shell.Spec{
		Context: ctx,
		Name:    binary,
		Args:    args,
		Dir:     controller.Root,
		Env:     resourceEnvForResource(controller.Root, controller.Home, manifest.Name),
		Stdin:   nil,
	})
	result := runCommandResource(ctx, cmd)
	if result.err != nil {
		if detail := strings.TrimSpace(string(result.output)); detail != "" {
			return fmt.Errorf("%w: %s", result.err, detail)
		}
	}
	return result.err
}

// credentialGapMessage gives the operator one line that names both what is
// wrong and how to fix it. The two classes stay distinct: a host condition
// tells the operator to repair the session, an unset value tells them to
// provision it.
func credentialGapMessage(gaps resourceenv.CredentialResolution) string {
	names := make([]string, 0, len(gaps.Missing))
	for _, gap := range gaps.Missing {
		names = append(names, gap.Env)
	}
	first := gaps.Missing[0]
	switch first.Reason {
	case resourceenv.GapProviderUnavailable:
		return "credential store unreachable, so " + strings.Join(names, ", ") + " could not be read: " + first.Remediation
	case resourceenv.GapProviderAbsent:
		return "no credential backend on this host, so " + strings.Join(names, ", ") + " could not be read: " + first.Remediation
	default:
		return "missing credentials: " + strings.Join(names, ", ") + "; " + first.Remediation
	}
}

type cloudAPIDriver struct{}

func (cloudAPIDriver) Name() string { return driversCliCloudAPI }

func (d cloudAPIDriver) Status(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, fast bool) (Status, error) {
	status := Status{
		Resource:   item,
		Installed:  true,
		Running:    true,
		StatusCode: StatusCodeOK,
		Message:    "configured",
	}
	if err := ensureSupportedPlatform(manifest); err != nil {
		status.StatusCode = StatusCodeUnsupportedPlatform
		status.Message = err.Error()
		status.ProbeError = err.Error()
		return status, nil
	}

	gaps, err := resourceenv.ResolveCredentialGaps(manifest)
	if err != nil {

		healthy := false
		status.Healthy = &healthy
		status.Health = scenarioruntime.HealthStatusUnhealthy
		status.StatusCode = StatusCodeCommandError
		status.Message = "credential declaration is invalid"
		status.ProbeError = err.Error()
		return status, nil
	}
	if len(gaps.Missing) > 0 {
		healthy := false
		status.Healthy = &healthy
		status.Health = scenarioruntime.HealthStatusUnhealthy
		status.Message = credentialGapMessage(gaps)
		if gaps.Provider != credentialauthority.ProviderAvailable {

			status.StatusCode = StatusCodeCommandError
			status.ProbeError = gaps.Missing[0].Detail
		}
		return status, nil
	}

	healthy := true
	status.Healthy = &healthy
	status.Health = scenarioruntime.HealthStatusHealthy

	if fast {
		return status, nil
	}
	if len(manifest.HealthChecks) > 0 {
		health, err := controller.runResourceHealthChecks(ctx, manifest)
		if err != nil {
			status.StatusCode = StatusCodeCommandError
			status.Message = driversCliHealthChecksFailed
			status.ProbeError = err.Error()
			return status, nil
		}
		status = applyHealthToStatus(status, health)
		if strings.TrimSpace(status.Message) == "" {
			if health.Healthy {
				status.Message = scenarioruntime.HealthStatusHealthy
			} else {
				status.Message = scenarioruntime.HealthStatusUnhealthy
			}
		}
	}

	return status, nil
}

func (d cloudAPIDriver) Run(ctx context.Context, controller *Controller, item Resource, manifest ResourceManifest, action string, args []string, stdout, stderr io.Writer) error {
	if err := ensureSupportedPlatform(manifest); err != nil {
		return &Error{
			Code:      ErrorCodeCommandUnavailable,
			Resource:  item.Name,
			Operation: action,
			Category:  "Platform",
			Err:       err,
		}
	}

	switch action {
	case driversCliStatus:
		status, err := d.Status(ctx, controller, item, manifest, !slices.Contains(args, "--no-fast"))
		if err != nil {
			return err
		}
		if slices.Contains(args, "--format") && nextArgValue(args, "--format") == string(cliout.FormatJSON) {
			return json.NewEncoder(stdout).Encode(map[string]any{
				"installed": status.Installed,
				"running":   status.Running,
				"healthy":   status.Healthy,
				"health":    status.Health,
				"message":   status.Message,
			})
		}
		_, err = fmt.Fprintf(stdout, "%s: %s\n", item.Name, status.Message)
		return err
	case driversCliInstall:
		return runInstallCommand(ctx, controller, manifest)
	case brokerTransportStart, brokerTransportRestart:
		_, err := fmt.Fprintf(stdout, "%s is a hosted API and does not have a local start step\n", item.Name)
		return err
	case brokerTransportStop:
		_, err := fmt.Fprintf(stdout, "%s is a hosted API and does not have a local stop step\n", item.Name)
		return err
	case driversCliLogs:
		if manifest.Capabilities.SupportsLogs {
			candidates := managedLogCandidates(controller, manifest)
			if len(candidates) > 0 {
				_, err := fmt.Fprintf(stdout, "%s managed logs may be available under:\n- %s\n", item.Name, strings.Join(candidates, "\n- "))
				return err
			}
		}
		_, err := fmt.Fprintf(stdout, "%s does not expose managed logs through the resource control plane\n", item.Name)
		return err
	default:
		return &Error{
			Code:      ErrorCodeCommandUnavailable,
			Resource:  item.Name,
			Operation: action,
			Category:  "Driver",
			Err:       fmt.Errorf("action %q is not supported by driver %q", action, d.Name()),
		}
	}
}

func externalCLIBinary(manifest ResourceManifest) string {
	if strings.TrimSpace(manifest.Binary) != "" {
		return strings.TrimSpace(manifest.Binary)
	}
	return manifest.Name
}
