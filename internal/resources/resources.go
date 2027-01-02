package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/projectstate"
	catalogpkg "github.com/vrooli/vrooli/internal/resources/catalog"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/vroolierr"
	capacitypkg "github.com/vrooli/vrooli/packages/capacity"
)

const (
	StatusCodeOK                   = "ok"
	StatusCodeUnavailable          = "unavailable"
	StatusCodeTimeout              = "timeout"
	StatusCodeCommandError         = "command_error"
	StatusCodeInvalidStatusPayload = "invalid_status_payload"
)

const (
	ErrorCodeCommandUnavailable = "command_unavailable"
	ErrorCodeOperationFailed    = "operation_failed"
	resourceConfigPath          = catalogpkg.ResourceConfigPath
)

type Controller struct {
	Root          string
	Home          string
	Environment   string
	operatorState *operatorstate.Service
	// NoReclaim requires manifest-derived starts to use only already-free capacity.
	NoReclaim bool
	// healthObservationOnly separates frequent process/health observations from
	// current on-disk artifact audits. Launch verification is always independent.
	healthObservationOnly bool
	// admitCapacity is an instance-scoped owner seam; nil uses canonical admission.
	admitCapacity           func(context.Context, capacity.AdmitOptions, func(context.Context) error) error
	managedDataDiskAdmitter capacitypkg.DiskJobAdmitter
	// The supervisor retains one controller so bounded recovery passes rotate
	// fairly across unresolved resources instead of retrying the first forever.
	openRGBPayloadEffects *openRGBPayloadEffects
	updateEffects         *managedUpdateEffects
	openRGBUpdateEffects  *openRGBPublicUpdateEffects
	updateResumeMu        sync.Mutex
	updateResumeAfter     string
	updateCleanupAfter    string
}

type noReclaimContextKey struct{}
type reuseCapacityClaimContextKey struct{}
type minimumCapacityClaimContextKey struct{}

func (c *Controller) operatorStateService() *operatorstate.Service {
	if c.operatorState != nil {
		return c.operatorState
	}
	return operatorstate.New(operatorstate.ConfigForOperator(c.Root, c.Home))
}

type (
	ConfigEntry     = catalogpkg.ConfigEntry
	CensusRow       = catalogpkg.CensusRow
	Error           = vroolierr.Error
	Resource        = catalogpkg.Resource
	Status          = resourcecontrol.Status
	StatusReport    = resourcecontrol.StatusReport
	DiscoveryReport = scenario.Report[Resource]
)

type commandResult struct {
	output []byte
	err    error
}

var (
	lookPathResourceFn = exec.LookPath
	runCommandResource = func(ctx context.Context, cmd *exec.Cmd) commandResult {
		output, err := cmd.CombinedOutput()
		return commandResult{output: output, err: err}
	}
)

func NewController(root, home string) *Controller {
	return &Controller{
		Root:        filepath.Clean(root),
		Home:        filepath.Clean(home),
		Environment: projectstate.SetupEnvironment(home, root, os.Getenv(projectstate.SetupEnvironmentVariable)),
	}
}

// ForHealthObservation returns an isolated read configuration. Its status
// records explicitly leave artifact verification unevaluated; it changes no
// acquisition or launch gate and never mutates the original controller.
func (c *Controller) ForHealthObservation() *Controller {
	return &Controller{
		Root: c.Root, Home: c.Home, Environment: c.Environment, operatorState: c.operatorState,
		NoReclaim: c.NoReclaim, healthObservationOnly: true, admitCapacity: c.admitCapacity,
		openRGBPayloadEffects: c.openRGBPayloadEffects, updateEffects: c.updateEffects,
		openRGBUpdateEffects: c.openRGBUpdateEffects,
	}
}

func (c *Controller) LoadManifest(path string) (ResourceManifest, error) {
	return manifestpkg.Load(path)
}

func (c *Controller) Discover() ([]Resource, error) {
	report, err := c.DiscoverReport()
	if err != nil {
		return nil, err
	}
	if len(report.Failures) > 0 {
		failure := report.Failures[0]
		return nil, fmt.Errorf("discover resource %s: %s", failure.Name, failure.Error)
	}
	return report.Items, nil
}

func (c *Controller) DiscoverReport() (DiscoveryReport, error) {
	deprecated, err := c.deprecatedNameSet()
	if err != nil {
		return DiscoveryReport{}, err
	}
	catalog, err := c.resourceCatalog()
	if err != nil {
		return DiscoveryReport{}, err
	}
	return catalog.DiscoverReport(catalogpkg.DiscoverOptions{
		DeprecatedNames: deprecated,
		ResolveCLIPath:  c.resolveCLIPath,
	})
}

func (c *Controller) Census() ([]CensusRow, error) {
	if _, err := c.deprecatedNameSet(); err != nil {
		return nil, err
	}
	catalog, err := c.resourceCatalog()
	if err != nil {
		return nil, err
	}
	return catalog.Census(catalogpkg.DiscoverOptions{ResolveCLIPath: c.resolveCLIPath})
}

func (c *Controller) discoverResource(name string) (*Resource, error) {
	deprecated, err := c.deprecatedNameSet()
	if err != nil {
		return nil, err
	}
	catalog, err := c.resourceCatalog()
	if err != nil {
		return nil, err
	}
	return catalog.DiscoverOne(name, catalogpkg.DiscoverOptions{
		DeprecatedNames: deprecated,
		ResolveCLIPath:  c.resolveCLIPath,
	})
}

func (c *Controller) resourceCatalog() (*catalogpkg.Service, error) {
	state, err := c.operatorStateService().Effective(context.Background())
	if err != nil {
		return nil, fmt.Errorf("read operator state for resource catalog: %w", err)
	}
	return catalogpkg.NewWithState(c.Root, state), nil
}

func (c *Controller) runResourceCommand(ctx context.Context, name, operation string, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd, err := c.commandForResourceContext(ctx, name, append([]string{operation}, args...)...)
	if err != nil {
		return err
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = errors.Join(ctx.Err(), err)
		}
		return &Error{
			Code:      ErrorCodeOperationFailed,
			Resource:  name,
			Operation: operation,
			Category:  "Runtime",
			Err:       err,
		}
	}
	return nil
}

// RunResourceCLI invokes the resource's installed CLI binary directly,
// bypassing the driver action whitelist. Use this for resource-local verbs
// (e.g. `ensure`) that aren't part of the shared lifecycle surface.
// args[0] is treated as the operation name for error attribution; pass the
// full argv including subcommand flags.
func (c *Controller) RunResourceCLI(name string, args []string, stdout, stderr io.Writer) error {
	return c.RunResourceCLIContext(context.Background(), name, args, stdout, stderr)
}

// RunResourceCLIContext invokes a resource-local verb with caller-owned
// cancellation. args[0] is the operation name for error attribution.
func (c *Controller) RunResourceCLIContext(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(args) == 0 {
		return fmt.Errorf("run resource CLI %s: args must include the operation name", name)
	}
	return c.runResourceCommand(ctx, name, args[0], args[1:], stdout, stderr)
}

// SettingsCanChange says beforehand why SetEnabled would be refused, for a
// caller that stops or removes something first.
func (c *Controller) SettingsCanChange(ctx context.Context) error {
	needsMove, err := c.operatorStateService().NeedsMove(ctx)
	if err != nil {
		return err
	}
	if needsMove {
		return operatorstate.ErrOlderSettings
	}
	return nil
}

func (c *Controller) SetEnabled(name string, enabled bool) error {
	patch := map[string]any{"resources": map[string]any{name: map[string]any{"enabled": enabled}}}
	data, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	service := c.operatorStateService()
	_, err = service.Apply(context.Background(), data)
	return err
}

// SetManagedServiceSource persists an operator's explicit source selection.
// Host-tool adoption is preflighted before state changes and never modifies the
// selected executable.
func (c *Controller) SetManagedServiceSource(ctx context.Context, name, mode string) (operatorstate.ResourceSourceChoice, error) {
	choice, err := c.managedServiceSourceChoice(ctx, name, mode)
	if err != nil {
		return operatorstate.ResourceSourceChoice{}, err
	}
	if err := c.persistManagedServiceSource(ctx, name, choice); err != nil {
		return choice, err
	}
	return choice, nil
}

func (c *Controller) managedServiceSourceChoice(ctx context.Context, name, mode string) (operatorstate.ResourceSourceChoice, error) {
	manifest, err := c.ResourceManifest(name)
	if err != nil {
		return operatorstate.ResourceSourceChoice{}, err
	}
	service := manifest.ManagedService
	if manifest.Driver != "managed-service" || service == nil || service.HostToolExecutable == "" || service.HostToolVersion == "" {
		return operatorstate.ResourceSourceChoice{}, fmt.Errorf("resource %s does not declare selectable managed-service sources", name)
	}
	switch mode {
	case "managed":
		return operatorstate.ResourceSourceChoice{Mode: "managed"}, nil
	case "host":

		var path string
		var err error
		if name == openRGBResourceName {
			path, err = resolveOpenRGBAdoptionPath(c.Home, service.HostToolExecutable)
		} else {
			path, err = exec.LookPath(service.HostToolExecutable)
		}
		if err != nil {
			return operatorstate.ResourceSourceChoice{}, fmt.Errorf("compatible host OpenRGB not found on PATH: %w", err)
		}
		path, err = filepath.Abs(path)
		if err != nil {
			return operatorstate.ResourceSourceChoice{}, err
		}
		if name == openRGBResourceName {
			digest, err := inspectOpenRGBAdoptedSource(ctx, path)
			if err != nil {
				return operatorstate.ResourceSourceChoice{}, err
			}
			return operatorstate.ResourceSourceChoice{Mode: "host", Executable: path, Version: openRGBAppImageVersion, SHA256: digest}, nil
		}

		cmd := exec.CommandContext(ctx, path, "--version")
		output, err := cmd.CombinedOutput()
		if err != nil {
			return operatorstate.ResourceSourceChoice{}, fmt.Errorf("read host OpenRGB version: %w: %s", err, strings.TrimSpace(string(output)))
		}
		version := strings.TrimSpace(string(output))
		if !compatibleHostToolVersion(version, service.HostToolVersion) {
			return operatorstate.ResourceSourceChoice{}, fmt.Errorf("host OpenRGB version is incompatible: expected %s, found %q", service.HostToolVersion, version)
		}
		digest, err := managedFileSHA256(path)
		if err != nil {
			return operatorstate.ResourceSourceChoice{}, fmt.Errorf("fingerprint adopted OpenRGB executable: %w", err)
		}
		return operatorstate.ResourceSourceChoice{Mode: "host", Executable: path, Version: service.HostToolVersion, SHA256: digest}, nil
	default:
		return operatorstate.ResourceSourceChoice{}, fmt.Errorf("source must be managed or host")
	}
}

// RestoreManagedServiceSource reinstates only the exact source previously
// qualified by explicit lighting setup. It never overrides a current choice,
// and host adoption is persisted only after the discovered executable matches
// the durable version and digest receipt.
func (c *Controller) RestoreManagedServiceSource(ctx context.Context, name, mode, version, sha256 string) error {
	state, err := c.operatorStateService().Load(ctx)
	if err != nil {
		return err
	}
	resource := state.Resources[name]
	if resource.Source != nil {
		return nil
	}
	if resource.Enabled == nil || !*resource.Enabled {
		return fmt.Errorf("resource %s is not explicitly enabled", name)
	}
	if mode != "managed" && mode != "host" {
		return fmt.Errorf("resource %s has no recoverable source mode", name)
	}
	choice, err := c.managedServiceSourceChoice(ctx, name, mode)
	if err != nil {
		return err
	}
	if mode == "host" && (choice.Version != version || choice.SHA256 != sha256) {
		return fmt.Errorf("resource %s host source differs from its previously qualified selection", name)
	}
	patch, err := json.Marshal(map[string]any{"resources": map[string]any{name: map[string]any{"source": choice}}})
	if err != nil {
		return err
	}
	service := c.operatorStateService()
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			state, err = service.Load(ctx)
			if err != nil {
				return err
			}
			resource = state.Resources[name]
			if resource.Source != nil {
				return nil
			}
			if resource.Enabled == nil || !*resource.Enabled {
				return fmt.Errorf("resource %s is not explicitly enabled", name)
			}
		}
		_, err = service.ApplyAtRevision(ctx, operatorstate.Revision(state), patch)
		if !errors.Is(err, operatorstate.ErrRevisionConflict) {
			return err
		}
	}
	return fmt.Errorf("restore %s source after concurrent operator-state updates: %w", name, operatorstate.ErrRevisionConflict)
}

func compatibleHostToolVersion(output, expected string) bool {
	expectedLine := strings.TrimSpace(expected)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == expectedLine {
			return true
		}
	}
	expected = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(expected), "v"))
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || !strings.EqualFold(strings.TrimSpace(fields[0]), "OpenRGB") {
			continue
		}
		version := strings.Trim(strings.TrimPrefix(strings.ToLower(fields[1]), "v"), ",;()[]")
		if version == expected {
			return true
		}
	}
	return false
}

func (c *Controller) persistManagedServiceSource(ctx context.Context, name string, choice operatorstate.ResourceSourceChoice) error {
	patch, err := json.Marshal(map[string]any{"resources": map[string]any{name: map[string]any{"source": choice}}})
	if err != nil {
		return err
	}
	_, err = c.operatorStateService().Apply(ctx, patch)
	return err
}

func (c *Controller) ManagedServiceSource(ctx context.Context, name string) (operatorstate.ResourceSourceChoice, bool, error) {
	doc, err := c.operatorStateService().Load(ctx)
	if err != nil {
		return operatorstate.ResourceSourceChoice{}, false, err
	}
	resource, ok := doc.Resources[name]
	if !ok || resource.Source == nil {
		return operatorstate.ResourceSourceChoice{}, false, nil
	}
	return *resource.Source, true, nil
}

func (c *Controller) readConfigEntries() (map[string]ConfigEntry, error) {
	catalog, err := c.resourceCatalog()
	if err != nil {
		return nil, err
	}
	entries, err := catalog.ReadConfigEntries()
	if err != nil {
		return nil, err
	}
	if err := c.seedOperatorState(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// EnabledResourceNames returns the effective resource choices after the
// one-time repository-to-operator-state adoption. Operator state is the
// mutable authority; callers must not read service.json directly after this
// boundary.
func (c *Controller) EnabledResourceNames() ([]string, error) {
	if _, err := c.readConfigEntries(); err != nil {
		return nil, err
	}
	doc, err := c.operatorStateService().Load(context.Background())
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(doc.Resources))
	for name, choice := range doc.Resources {
		if choice.Enabled != nil && *choice.Enabled {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// seedOperatorState adopts legacy repository enabled values once. The
// repository manifest remains readable for migration, but after adoption the
// operator-state document is the only mutable authority.
func (c *Controller) seedOperatorState(entries map[string]ConfigEntry) error {
	if len(entries) == 0 {
		return nil
	}
	service := c.operatorStateService()
	doc, err := service.Load(context.Background())
	if err != nil {
		return err
	}
	patchResources := make(map[string]any)
	for name, entry := range entries {
		if _, exists := doc.Resources[name]; exists {
			continue
		}
		patchResources[name] = map[string]any{"enabled": entry.Enabled}
	}
	if len(patchResources) == 0 {
		return nil
	}
	patch, err := json.Marshal(map[string]any{"resources": patchResources})
	if err != nil {
		return err
	}
	if _, err := service.Apply(context.Background(), patch); err != nil {
		return fmt.Errorf("seed resource choices into operator state: %w", err)
	}
	for name := range patchResources {
		log.Printf("adopted resources.%s.enabled from .vrooli/service.json into operator state", name)
	}
	return nil
}
