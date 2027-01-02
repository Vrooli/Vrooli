package resources

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
	internalcontrol "github.com/vrooli/vrooli/internal/control"
	catalogpkg "github.com/vrooli/vrooli/internal/resources/catalog"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/internal/values"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func (c *Controller) statusForResource(item Resource, fast bool) (Status, error) {
	return c.resourceControl().StatusForResource(item, fast)
}

func (c *Controller) resourceControl() *resourcecontrol.Service {
	return &resourcecontrol.Service{
		DiscoverFn: func() ([]catalogpkg.Resource, error) {
			return c.Discover()
		},
		DiscoverReportFn: func() (scenario.Report[catalogpkg.Resource], error) {
			return c.DiscoverReport()
		},
		DiscoverOneFn: func(name string) (*catalogpkg.Resource, error) {
			return c.discoverResource(name)
		},
		IsDeprecatedFn:    c.IsDeprecated,
		IsBlueprintArchFn: c.IsBlueprintArchived,
		LoadManifestFn: func(path string) (ResourceManifest, error) {
			return c.LoadManifest(path)
		},
		DriverStatusFn: func(ctx context.Context, item catalogpkg.Resource, manifest ResourceManifest, fast bool) (resourcecontrol.Status, error) {
			driver, err := driverForManifest(manifest)
			if err != nil {
				return Status{}, err
			}
			observer := c
			if observationOnly(ctx) {
				observer = c.ForHealthObservation()
			}
			return driver.Status(ctx, observer, item, manifest, fast)
		},
		StartupTimeoutFn: func(manifest ResourceManifest) time.Duration {
			seconds := managedServiceStartTimeoutSeconds(c, manifest)
			if seconds <= 0 {
				seconds = 60
			}
			if uint64(seconds) > uint64((1<<63-1)/time.Second) {
				return 0
			}
			return tuning.ManagedServiceConfiguredTimeout(time.Duration(seconds) * time.Second)
		},
		DriverRunFn: func(ctx context.Context, item catalogpkg.Resource, manifest ResourceManifest, operation string, args []string, stdout, stderr io.Writer) error {
			driver, err := driverForManifest(manifest)
			if err != nil {
				return err
			}
			run := func(ctx context.Context) error {
				return driver.Run(ctx, c, item, manifest, operation, args, stdout, stderr)
			}
			if manifest.Driver == "managed-service" {
				return run(ctx)
			} // admission follows that driver's lifecycle lock
			return c.withResourceCapacity(ctx, item.Name, operation, run)
		},
		RunResourceCommandFn: func(ctx context.Context, name, operation string, args []string, stdout, stderr io.Writer) error {
			return c.withResourceCapacity(ctx, name, operation, func(ctx context.Context) error {
				return c.runResourceCommand(ctx, name, operation, args, stdout, stderr)
			})
		},
		CommandForResourceFn: c.commandForResource,
		RunCommandFn: func(ctx context.Context, cmd *exec.Cmd) resourcecontrol.CommandResult {
			result := runCommandResource(ctx, cmd)
			return resourcecontrol.CommandResult{Output: result.output, Err: result.err}
		},
		BeforeStartFn: c.waitUntilNotStopping,
		AfterChangeFn: c.recordAfterChange,
	}
}

func (c *Controller) Status(name string, fast bool) (Status, error) {
	return c.StatusContext(context.Background(), name, fast)
}

// StatusContext preserves caller cancellation through resource probing.
func (c *Controller) StatusContext(ctx context.Context, name string, fast bool) (Status, error) {
	status, err := c.resourceControl().StatusContext(ctx, name, fast)
	if err != nil {
		return status, err
	}
	status, err = c.withEffectiveCapacity(status)
	if err != nil {
		return status, err
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	return status, nil
}

func (c *Controller) ListStatuses(fast bool, onlyEnabled bool) ([]Status, error) {
	report, err := c.ListStatusesReport(fast, onlyEnabled)
	return report.Items, err
}

// ListStatusesReport asks every resource now, which takes seconds and much of
// the processor. A reader that only wants to show or count uses
// LastKnownStatuses.
func (c *Controller) ListStatusesReport(fast bool, onlyEnabled bool) (StatusReport, error) {
	report, err := c.resourceControl().ListStatusesReport(fast, onlyEnabled)
	if err != nil {
		return report, err
	}
	for index := range report.Items {
		report.Items[index], err = c.withEffectiveCapacity(report.Items[index])
		if err != nil {
			return report, err
		}
	}
	return report, nil
}

func (c *Controller) Run(name string, args []string, stdout, stderr io.Writer) error {
	return c.RunContext(context.Background(), name, args, stdout, stderr)
}

// RunContext preserves the caller's cancellation through single-resource control.
func (c *Controller) RunContext(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.resourceControl().RunContext(ctx, name, args, stdout, stderr)
}

// RunContextWithCapacityClaim applies request-scoped strict admission and can
// reuse one exact active claim previously admitted by the resource owner.
func (c *Controller) RunContextWithCapacityClaim(ctx context.Context, name string, args []string, stdout, stderr io.Writer, noReclaim bool, claimID string, minimumBytes int64) error {
	claimID = strings.TrimSpace(claimID)
	if minimumBytes < 0 || (claimID != "" && (!noReclaim || minimumBytes <= 0)) || (minimumBytes > 0 && claimID == "") {
		return fmt.Errorf("an owner-admitted capacity claim requires --no-reclaim and a positive minimum")
	}
	if noReclaim {
		ctx = context.WithValue(ctx, noReclaimContextKey{}, true)
	}
	if claimID != "" {
		ctx = context.WithValue(ctx, reuseCapacityClaimContextKey{}, claimID)
	}
	if minimumBytes > 0 {
		ctx = context.WithValue(ctx, minimumCapacityClaimContextKey{}, minimumBytes)
	}
	return c.RunContext(ctx, name, args, stdout, stderr)
}

func (c *Controller) StartAll(stdout, stderr io.Writer) (internalcontrol.StartReport, error) {
	return c.resourceControl().StartAll(stdout, stderr)
}

func (c *Controller) StopAll(stdout, stderr io.Writer) (internalcontrol.StopReport, error) {
	return c.resourceControl().StopAll(stdout, stderr)
}

func (c *Controller) resolveCLIPath(name string) (string, bool) {
	if lookPathResourceFn == nil {
		return "", false
	}
	if path, err := lookPathResourceFn("resource-" + name); err == nil {
		return path, true
	}
	return "", false
}

func (c *Controller) commandForResource(name string, args ...string) (*exec.Cmd, error) {
	return c.commandForResourceContext(context.Background(), name, args...)
}

func (c *Controller) commandForResourceContext(ctx context.Context, name string, args ...string) (*exec.Cmd, error) {
	if path, ok := c.resolveCLIPath(name); ok {
		env := resourceEnvForResource(c.Root, c.Home, name)
		var runAsUser string
		// Resource CLIs need the same provider-selected, non-secret runtime
		// context as lifecycle operations. In particular, a managed-service
		// client must not fall back to a legacy Docker adapter simply because it
		// was invoked through `vrooli resource` rather than by the supervisor.
		if manifest, err := c.LoadManifest(filepath.Join(c.Root, "resources", name, "resource.json")); err == nil {
			env, err = resourceEnvForManifest(c.Root, c.Home, manifest)
			if err != nil {
				return nil, err
			}
			if manifest.ManagedService == nil {
				return shell.Command(shell.Spec{
					Context: ctx,
					Name:    path,
					Args:    args,
					Dir:     c.Root,
					Env:     env,
				}), nil
			}
			// The CLI talks to the service that is running, where it is.
			for _, port := range resourceenv.WithRunningPorts(c.Home, manifest).Ports {
				portValue := manifestpkg.RuntimePortValue(manifest, port)
				if portValue > 0 {
					env = values.SetEnv(env, resourcedeployment.ServicePortEnvironmentName(port.Name), fmt.Sprintf("%d", portValue))
				}
			}
			for key, value := range manifestpkg.ServiceEnvironment(manifest) {
				env = values.SetEnv(env, key, value)
			}
			env = renderManagedServiceEnvironment(env, manifestpkg.ServiceEnvironment(manifest))
			if artifact, err := managedServiceArtifactPath(c, manifest); err == nil {
				env = values.SetEnv(env, "VROOLI_MANAGED_SERVICE_ARTIFACT", artifact)
			}
			if userName := strings.TrimSpace(manifest.ManagedService.RunAsUser); userName != "" && os.Geteuid() == 0 {
				runAsUser = userName
			}
		}
		// Keep privileged target execution safe even when a sealed release has
		// an older or temporarily unreadable declaration. PostgreSQL is the
		// current root-target managed service and has an explicit OS requirement.
		if runAsUser == "" && os.Geteuid() == 0 && os.Getenv("VROOLI_CLI_ARTIFACT_MODE") == "1" && strings.TrimSpace(name) == "postgres" {
			runAsUser = "postgres"
		}
		if runAsUser != "" && os.Geteuid() == 0 {
			return shell.Command(shell.Spec{Context: ctx, Name: "runuser", Args: append([]string{"--preserve-environment", "--user", runAsUser, "--", path}, args...), Dir: c.Root, Env: env}), nil
		}
		return shell.Command(shell.Spec{
			Context: ctx,
			Name:    path,
			Args:    args,
			Dir:     c.Root,
			Env:     env,
		}), nil
	}

	return nil, &Error{
		Code:      ErrorCodeCommandUnavailable,
		Resource:  name,
		Operation: "invoke",
		Category:  "Environment",
		Err:       fmt.Errorf("no installed CLI"),
	}
}

func (c *Controller) deprecatedNameSet() (map[string]struct{}, error) {
	items, err := c.loadDeprecatedResources()
	if err != nil {
		return nil, err
	}
	result := make(map[string]struct{}, len(items))
	for _, item := range items {
		result[item.Name] = struct{}{}
	}
	return result, nil
}

// withResourceCapacity is shared by standalone, batch and scenario callers.
// Managed services call it only after acquiring their lifecycle owner lock.
func (c *Controller) withResourceCapacity(ctx context.Context, name, operation string, run func(context.Context) error) error {
	if operation != "start" && operation != "restart" {
		return run(ctx)
	}
	admit := c.admitCapacity
	if admit == nil {
		admit = capacity.WithResourceAdmission
	}
	noReclaim, _ := ctx.Value(noReclaimContextKey{}).(bool)
	claimID, _ := ctx.Value(reuseCapacityClaimContextKey{}).(string)
	minimumBytes, _ := ctx.Value(minimumCapacityClaimContextKey{}).(int64)
	model, _ := ctx.Value(whisperLaunchModelKey{}).(capacity.ModelIdentity)
	return admit(ctx, capacity.AdmitOptions{ExpectedModel: model, Root: c.Root, ResourceName: name, NoReclaim: c.NoReclaim || noReclaim, ReuseClaimID: claimID, MinimumClaimBytes: minimumBytes, OperatorChoices: c.capacityChoices, Log: os.Stderr}, run)
}

// capacityChoices reads the operator's per-resource capacity choices, which
// admission sizing needs to identify a footprint that depends on a tunable.
func (c *Controller) capacityChoices(ctx context.Context) (map[string]capacity.FitResourceChoice, error) {
	doc, err := c.operatorStateService().Effective(ctx)
	if err != nil {
		return nil, err
	}
	return doc.CapacityChoices(), nil
}
