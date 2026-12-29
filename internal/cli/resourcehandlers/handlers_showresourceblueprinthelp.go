package resourcehandlers

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"

	resourceapp "github.com/vrooli/vrooli/internal/app/resource"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/resources"
)

func showResourceBlueprintHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource blueprint <subcommand> [options]", "Resource Blueprints", resourcecli.BlueprintCommandSpecs())
}

func showResourceArchiveHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource archive <subcommand> [options]", "Resource Archive", resourcecli.ArchiveCommandSpecs())
}

func showResourceSchemaHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource schema <subcommand> [options]", "Resource Schema", resourcecli.SchemaCommandSpecs())
}

func showResourceAcquisitionHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource acquisition <subcommand> [options]", "Resource Acquisition", resourcecli.AcquisitionCommandSpecs())
}

func showResourceAccelerationHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource acceleration <subcommand> [options]", "Resource Acceleration", resourcecli.AccelerationCommandSpecs())
}

// acquisitionFactProvenance answers "where did each fact that selected this
// artifact come from". Every emitted accelerator fact must appear, otherwise an
// operator reading `vrooli resource acquisition explain` sees a selection with
// no way to check the input that drove it.
func acquisitionFactProvenance(snapshot hostinventory.Snapshot) map[string]hostinventory.Provenance {
	result := map[string]hostinventory.Provenance{}
	for _, key := range []string{"os", "arch"} {
		if provenance, ok := snapshot.FieldProvenance[key]; ok {
			result[key] = provenance
		}
	}
	for key, provenance := range snapshot.AcceleratorFactProvenance() {
		result[key] = provenance
	}
	return result
}

func writeResourceAcquisitionExplanation(w io.Writer, format cliout.Format, result resourceapp.AcquisitionExplanation) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, result) }, func(w io.Writer) error {
		_, _ = fmt.Fprintf(w, "Resource: %s\n", result.Resource)
		_, _ = fmt.Fprintln(w, "Facts:")
		for key, value := range result.Facts {
			_, _ = fmt.Fprintf(w, "- %s=%s\n", key, value)
		}
		if result.Acquisition == nil {
			_, _ = fmt.Fprintln(w, "Acquisition: not declared")
			return nil
		}
		_, _ = fmt.Fprintln(w, "Candidates:")
		for _, candidate := range result.Resolution.Candidates {
			selection := ""
			if candidate.Selected {
				selection = " [selected]"
			}
			_, _ = fmt.Fprintf(w, "- #%d when=%v: %s%s\n", candidate.Index, candidate.When, candidate.Reason, selection)
		}
		for _, part := range result.ComposeCache {
			miss := "download size unknown on miss"
			if part.ArchiveDownloadBytes != nil {
				miss = fmt.Sprintf("archive download=%d bytes on miss", *part.ArchiveDownloadBytes)
			}
			_, _ = fmt.Fprintf(w, "Compose part %s (%s): cache=%s; %s; use --offline to forbid acquisition\n", part.Role, part.Kind, part.CacheState, miss)
		}
		if result.Closure != nil {
			_, _ = fmt.Fprintf(w, "Runtime closure: %s\n", result.Closure.State)
			if len(result.Closure.Unresolved) > 0 {
				_, _ = fmt.Fprintf(w, "  unresolved: %s\n", strings.Join(result.Closure.Unresolved, ", "))
			}
			if result.Closure.Reason != "" {
				_, _ = fmt.Fprintf(w, "  reason: %s\n", result.Closure.Reason)
			}
		}
		if result.Resolution.Selected >= 0 {
			_, _ = fmt.Fprintf(w, "Selected candidate: #%d\n", result.Resolution.Selected)
		} else {
			_, _ = fmt.Fprintln(w, "Selected candidate: none")
		}
		return nil
	})
}

func newResourceCommandService[C any](deps rootcli.HandlerDeps[C], ctx C, controller *resources.Controller) resourceapp.Service {
	return resourceapp.Service{
		Resources: controller,
		Stdout:    deps.Stdout(ctx),
		Stderr:    deps.Stderr(ctx),
	}
}

func runResourceSubcommandSet[C any](
	ctx C,
	controller *resources.Controller,
	args []string,
	usage func(io.Writer),
	command string,
	handlers map[string]rootcli.ResourceHandler[C],
	stdout func(C) io.Writer,
) error {
	if len(args) == 0 || (len(args) == 1 && commandtree.WantsHelp(args)) {
		usage(stdout(ctx))
		return nil
	}
	handler, ok := handlers[commandtree.NormalizeName(args[0])]
	if !ok {
		return rootcli.UsageErrorf(command, "unknown %s command: %s", command, args[0])
	}
	return handler(ctx, controller, args[1:])
}

// installResourceHandler is install plus the one flag that distinguishes
// "stage this if it is missing" from "the host changed, replace what is
// staged". Without the second, a needs_reacquire resource has a diagnosis and
// no cure.
func installResourceHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.ResourceHandler[C] {
	base := singleResourceControlHandler(deps, "install")
	return func(ctx C, controller *resources.Controller, args []string) error {
		names := make([]string, 0, len(args))
		reacquire := false
		for _, arg := range args {
			if strings.TrimSpace(arg) == "--reacquire" {
				reacquire = true
				continue
			}
			names = append(names, arg)
		}
		if !reacquire {
			return base(ctx, controller, names)
		}
		if len(names) != 1 {
			return rootcli.UsageErrorf("resource install", "resource install --reacquire requires exactly one resource name")
		}
		if err := controller.DiscardStagedArtifact(names[0], deps.Stderr(ctx)); err != nil {
			return err
		}
		return base(ctx, controller, names)
	}
}

func singleResourceControlHandler[C any](deps rootcli.HandlerDeps[C], action string) rootcli.ResourceHandler[C] {
	return func(ctx C, controller *resources.Controller, args []string) error {
		req, err := resourcecli.ParseControlRequest(action, args)
		if err != nil {
			if commandtree.HandleHelp(deps.Stdout(ctx), err) {
				return nil
			}
			return err
		}
		operationCtx := rootcli.ResolveOperationContext(deps, ctx)
		if err := operationCtx.Err(); err != nil {
			return err
		}
		if action == "uninstall" { // it also saves that the resource is off
			if err := controller.SettingsCanChange(operationCtx); err != nil {
				return err
			}
		}
		if action != "logs" { // Reading, as status and info do, needs no build.
			if err := ensureNamedResourceCLI(deps, ctx, req.Name); err != nil {
				return err
			}
		}
		if err := operationCtx.Err(); err != nil {
			return err
		}
		if err := enforceResourceHostRequirements(ctx, deps, controller, req.Name, action); err != nil {
			return err
		}
		if err := operationCtx.Err(); err != nil {
			return err
		}
		operationArgs := []string{action}
		if action == "logs" && req.TailLines > 0 {
			operationArgs = append(operationArgs, "--tail", strconv.Itoa(req.TailLines))
		}
		if action == "uninstall" {
			return uninstallThenDisable(req.Name,
				func() error {
					return controller.RunContextWithCapacityClaim(operationCtx, req.Name, operationArgs, deps.Stdout(ctx), deps.Stderr(ctx), req.NoReclaim, req.CapacityClaimID, req.CapacityClaimMinBytes)
				},
				func() error { return controller.SetEnabled(req.Name, false) },
			)
		}
		return controller.RunContextWithCapacityClaim(operationCtx, req.Name, operationArgs, deps.Stdout(ctx), deps.Stderr(ctx), req.NoReclaim, req.CapacityClaimID, req.CapacityClaimMinBytes)
	}
}

func uninstallThenDisable(name string, uninstall, disable func() error) error {
	if err := uninstall(); err != nil {
		return err
	}
	if err := disable(); err != nil {
		return fmt.Errorf("resource %s was uninstalled but its disabled state could not be saved: %w", name, err)
	}
	return nil
}

// enforceResourceHostRequirements installs the declared hostTools and
// hostSafeguards for the target resource before install/start/restart actions
// so the resource is not invoked with missing tools. It is a no-op for other
// actions and for resources that declare nothing.
func enforceResourceHostRequirements[C any](ctx C, deps rootcli.HandlerDeps[C], controller *resources.Controller, name, action string) error {
	if _, ok := actionsRequiringHostRequirements[action]; !ok {
		return nil
	}
	if enforceHostRequirementsFn == nil {
		return nil
	}
	environment := controller.Environment
	// A sealed production artifact has no checkout setup marker. Its
	// production contract applies even when the caller is a developer.
	if os.Getenv("VROOLI_CLI_ARTIFACT_MODE") == "1" {
		environment = "production"
	}
	if _, err := enforceHostRequirementsFn(vrooliruntime.Options{
		Root:        controller.Root,
		Home:        controller.Home,
		Environment: hostreqspec.NormalizeEnvironment(environment),
		When:        "develop",
		Resources:   name,
		Scenarios:   "none",
		AutoInstall: true,
		Stdout:      deps.Stdout(ctx),
		Stderr:      deps.Stderr(ctx),
		Label:       "resource:" + name,
	}); err != nil {
		return err
	}
	return nil
}

func ensureNamedResourceCLI[C any](deps rootcli.HandlerDeps[C], ctx C, name string) error {
	if deps.EnsureCLI == nil {
		return nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	return deps.EnsureCLI(ctx, name)
}

func resourceToggleHandler[C any](deps rootcli.HandlerDeps[C], enabled bool) rootcli.ResourceHandler[C] {
	return resourceToggleHandlerWithLighting(deps, enabled, runtimeapp.Service{})
}

func resourceToggleHandlerWithLighting[C any](deps rootcli.HandlerDeps[C], enabled bool, app runtimeapp.Service) rootcli.ResourceHandler[C] {
	return func(ctx C, controller *resources.Controller, args []string) error {
		action := "enable"
		if !enabled {
			action = "disable"
		}
		if len(args) != 1 {
			return rootcli.UsageErrorf("resource "+action, "resource %s requires exactly one resource name", action)
		}
		// Nothing stops when that cannot be saved.
		if err := controller.SettingsCanChange(rootcli.ResolveOperationContext(deps, ctx)); err != nil {
			return err
		}
		if !enabled && args[0] == "openrgb" {
			// Use the same durable lighting intent and exact native retirement
			// owner as runtime lighting disable. A generic stop cannot revoke
			// admitted update wrappers or fence a concurrent reconciliation.
			actions, err := app.NewNativeLightingActions(controller.Root, controller.Home, runtimeapp.EnsureNativeLightingScenario)
			if err != nil {
				return err
			}
			if err := actions.Control.Disable(rootcli.ResolveOperationContext(deps, ctx)); err != nil {
				return err
			}
		} else if !enabled {
			// Disabled resources are excluded from future start-all runs. Stop
			// the current instance first so disable is also an immediate runtime
			// boundary (notably for host-facing services such as OpenRGB).
			manifest, err := controller.ResourceManifest(args[0])
			if err != nil {
				return err
			}
			operationCtx := rootcli.ResolveOperationContext(deps, ctx)
			if err := operationCtx.Err(); err != nil {
				return err
			}
			if err := stopBeforeDisable(args[0], manifest,
				func() error {
					return controller.RunContext(operationCtx, args[0], []string{"stop"}, deps.Stdout(ctx), deps.Stderr(ctx))
				},
				func() error { return controller.SetEnabled(args[0], false) },
			); err != nil {
				return err
			}
		} else if err := controller.SetEnabled(args[0], enabled); err != nil {
			return err
		}
		if enabled && deps.EnsureCLI != nil {
			if err := deps.EnsureCLI(ctx, args[0]); err != nil {
				return err
			}
		}
		_, _ = fmt.Fprintf(deps.Stdout(ctx), "Updated %s: enabled=%t\n", args[0], enabled)
		return nil
	}
}

func stopBeforeDisable(name string, manifest resources.ResourceManifest, stop, disable func() error) error {
	if manifest.Driver == "managed-service" {
		if err := stop(); err != nil {
			return fmt.Errorf("stop resource %s before disabling: %w", name, err)
		}
	}
	return disable()
}

func parseResourceListRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseListRequest(args)
	return req, mapResourceParseError("resource list", err)
}

func parseResourceCensusRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseCensusRequest(args)
	return req, mapResourceParseError("resource census", err)
}

func parseResourceCLISyncRequest(args []string) (resourcecli.CLISyncRequest, error) {
	req, err := resourcecli.ParseCLISyncRequest(args)
	return req, mapResourceParseError("resource cli-sync", err)
}

func parseResourceValidateRequest(args []string) (resourcecli.ValidateRequest, error) {
	req, err := resourcecli.ParseValidateRequest(args)
	return req, mapResourceParseError("resource validate", err)
}

func parseResourceStatusRequest(args []string) (resourcecli.StatusRequest, error) {
	req, err := resourcecli.ParseStatusRequest(args)
	return req, mapResourceParseError("resource status", err)
}

func parseResourceInfoRequest(args []string) (resourcecli.NameRequest, error) {
	req, err := resourcecli.ParseInfoRequest(args)
	return req, mapResourceParseError("resource info", err)
}

func parseResourceDeprecateRequest(args []string) (resourcecli.NameRequest, error) {
	req, err := resourcecli.ParseDeprecateRequest(args)
	return req, mapResourceParseError("resource deprecate", err)
}

func parseResourceListDeprecatedRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseListDeprecatedRequest(args)
	return req, mapResourceParseError("resource list-deprecated", err)
}

func parseResourceRestoreRequest(args []string) (resourcecli.NameRequest, error) {
	req, err := resourcecli.ParseRestoreRequest(args)
	return req, mapResourceParseError("resource restore", err)
}

func parseResourceArchiveToBlueprintRequest(args []string) (resourcecli.NameRequest, error) {
	req, err := resourcecli.ParseArchiveToBlueprintRequest(args)
	return req, mapResourceParseError("resource archive-to-blueprint", err)
}

func parseResourceListBlueprintArchivedRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseListBlueprintArchivedRequest(args)
	return req, mapResourceParseError("resource list-blueprint-archived", err)
}

func parseResourceRestoreBlueprintRequest(args []string) (resourcecli.NameRequest, error) {
	req, err := resourcecli.ParseRestoreBlueprintRequest(args)
	return req, mapResourceParseError("resource restore-blueprint", err)
}

func parseResourceArchiveGCRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseArchiveGCRequest(args)
	return req, mapResourceParseError("resource archive gc", err)
}

func parseResourceArchiveBlueprintGCRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseArchiveBlueprintGCRequest(args)
	return req, mapResourceParseError("resource archive gc-blueprints", err)
}

func parseResourceBlueprintListRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseBlueprintListRequest(args)
	return req, mapResourceParseError("resource blueprint list", err)
}

func parseResourceBlueprintInfoRequest(args []string) (resourcecli.NameRequest, error) {
	req, err := resourcecli.ParseBlueprintInfoRequest(args)
	return req, mapResourceParseError("resource blueprint info", err)
}

func parseResourceBlueprintSearchRequest(args []string) (resourcecli.BlueprintSearchRequest, error) {
	req, err := resourcecli.ParseBlueprintSearchRequest(args)
	return req, mapResourceParseError("resource blueprint search", err)
}

func parseResourceBlueprintValidateRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseBlueprintValidateRequest(args)
	return req, mapResourceParseError("resource blueprint validate", err)
}

func parseResourceStartAllRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseStartAllRequest(args)
	return req, mapResourceParseError("resource start-all", err)
}

func parseResourceStopAllRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseStopAllRequest(args)
	return req, mapResourceParseError("resource stop-all", err)
}

func parseResourceSchemaValidateRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseSchemaValidateRequest(args)
	return req, mapResourceParseError("resource schema validate", err)
}

func parseResourceSchemaSyncRequest(args []string) (resourcecli.NoArgsRequest, error) {
	req, err := resourcecli.ParseSchemaSyncRequest(args)
	return req, mapResourceParseError("resource schema sync", err)
}

func mapResourceParseError(command string, err error) error {
	if err == nil {
		return nil
	}
	if helpErr, ok := err.(interface{ HelpText() string }); ok {
		return rootcli.CommandHelpOnly(helpErr.HelpText())
	}
	return rootcli.UsageErrorf(command, "%s", err.Error())
}

func renderResourceStatusResponse(w io.Writer, format cliout.Format, resp resourceapp.StatusResponse) error {
	if resp.Item != nil {
		return resourcecli.WriteStatus(w, format, *resp.Item)
	}
	return resourcecli.WriteStatuses(w, format, resp.Items, resp.Failures)
}

func renderResourceListResponse(w io.Writer, format cliout.Format, resp resourceapp.ListResponse) error {
	return resourcecli.WriteList(w, format, resp.Items, resp.Failures)
}

func renderResourceValidateResponse(w io.Writer, format cliout.Format, report resources.ResourceValidationReport) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return resourcecli.WriteValidationReportJSON(w, report) }, func(w io.Writer) error {
		status := "passed"
		if !report.Passed {
			status = "failed"
		}
		if _, err := io.WriteString(w, "Resource validation "+status+"\n"); err != nil {
			return err
		}
		for _, item := range report.Items {
			if len(item.Issues) == 0 {
				continue
			}
			if _, err := io.WriteString(w, "- "+item.Name+"\n"); err != nil {
				return err
			}
			for _, issue := range item.Issues {
				if _, err := io.WriteString(w, "  ["+issue.Severity+"] "+issue.Message+"\n"); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func renderResourceControlReportResponse(w io.Writer, format cliout.Format, resp resourceapp.ControlReportResponse) error {
	switch {
	case resp.Start != nil:
		return resourcecli.WriteControlReport(w, format, "report", "Started", resp.Start, resp.Start.Started, resp.Start.Failed)
	case resp.Stop != nil:
		return resourcecli.WriteControlReport(w, format, "report", "Stopped", resp.Stop, resp.Stop.Stopped, resp.Stop.Failed)
	default:
		return nil
	}
}

func renderResourceBlueprintSearchResponse(w io.Writer, format cliout.Format, resp resourceapp.BlueprintSearchResponse) error {
	return resourcecli.WriteBlueprintSearch(w, format, resp.Query, resp.Items)
}
