package resourcehandlers

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/upstreamcheck"
	resourceapp "github.com/vrooli/vrooli/internal/app/resource"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/resources"
	wordpressresource "github.com/vrooli/vrooli/internal/resources/wordpress"
)

func writeN8NRuntimeResponse(w io.Writer, response any, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(w)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(response); err != nil {
			return fmt.Errorf("encode n8n runtime response: %w", err)
		}
		return nil
	}
	data, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return fmt.Errorf("encode n8n runtime response: %w", err)
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

func showResourceN8NHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:\n  vrooli resource n8n runtime <subcommand> [options]\n\nTask-scoped n8n owner commands:")
	_, _ = fmt.Fprintln(w, "    runtime             Manage isolated per-Sandbox runtime containers")
}

func showResourceN8NRuntimeHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource n8n runtime <subcommand> [options]", "n8n Runtime", resourcecli.N8NRuntimeCommandSpecs())
}

func buildResourceWordPressHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	items := map[resourcecli.WordPressCommandID]rootcli.ResourceHandler[C]{}
	for _, spec := range resourcecli.WordPressCommandSpecs() {
		action := spec.Handler
		items[action] = resourceCommandWithFormat(deps, func(ctx C, controller *resources.Controller, args []string, format cliout.Format) error {
			request, err := resourcecli.ParseWordPressRequest(action, args)
			if err != nil {
				return err
			}
			if action == resourcecli.WordPressGradeGround {
				groundPath := filepath.Join(controller.Root, "resources", "wordpress", "ground", "levels.json")
				recipePath := filepath.Join(controller.Root, "resources", "wordpress", "recipes", "recipes.json")
				ground, err := wordpressresource.LoadGround(groundPath, recipePath)
				if err != nil {
					return err
				}
				response, err := ground.GradeFixtures(groundPath)
				if err != nil {
					return err
				}
				return writeN8NRuntimeResponse(deps.Stdout(ctx), response, request.JSON || format == cliout.FormatJSON)
			}
			owner, err := newWordPressResourceOwner(controller)
			if err != nil {
				return err
			}
			opCtx := rootcli.ResolveOperationContext(deps, ctx)
			var response any
			switch action {
			case resourcecli.WordPressAcquire:
				response, err = owner.AcquireImages(opCtx)
			case resourcecli.WordPressStart:
				response, err = owner.Start(opCtx, request.SiteID)
			case resourcecli.WordPressStop:
				response, err = owner.Stop(opCtx, request.SiteID)
			case resourcecli.WordPressReset:
				response, err = owner.Reset(opCtx, request.SiteID)
			case resourcecli.WordPressStatus:
				response, err = owner.Status(opCtx, request.SiteID)
			case resourcecli.WordPressSnapshot:
				response, err = owner.Snapshot(opCtx, request.SiteID)
			case resourcecli.WordPressApplyRecipe:
				response, err = owner.ApplyRecipe(opCtx, request.SiteID, request.RecipeID, filepath.Join(controller.Root, "resources", "wordpress", "recipes", "recipes.json"))
			case resourcecli.WordPressInstallDestination:
				sharedJobs := filepath.Join(controller.Root, "resources", "wordpress", "jobs", "shared")
				response, err = owner.InstallDeliveryDestination(opCtx, request.SiteID, filepath.Join(sharedJobs, "vrooli-delivery-destination.php"), filepath.Join(sharedJobs, "vrooli-form-event-id.js"))
			case resourcecli.WordPressVerifyDestination:
				response, err = owner.VerifyDeliveryDestination(opCtx, request.SiteID)
			case resourcecli.WordPressVerifyContent:
				response, err = owner.VerifyCoreContentGround(opCtx, request.SiteID)
			case resourcecli.WordPressMigrateContent:
				response, err = owner.MigrateCoreContent(opCtx, request.SourceSiteID, request.TargetSiteID)
			case resourcecli.WordPressPlanContentMigration:
				response, err = owner.PlanCoreContentMigration(opCtx, request.SourceSiteID, request.TargetSiteID)
			case resourcecli.WordPressExportContent:
				response, err = owner.ExportCoreContentArchive(opCtx, request.SiteID)
			case resourcecli.WordPressUpdateContentMetric:
				response, err = owner.UpdateCoreContentMetric(opCtx, request.SiteID, request.ContentSlug, request.ContentMetric)
			case resourcecli.WordPressSetContentTerm:
				response, err = owner.SetCoreContentTerm(opCtx, request.SiteID, request.ContentSlug, request.Taxonomy, request.TermName, request.TermPresent)
			case resourcecli.WordPressAuditCoreContent:
				response, err = owner.AuditCoreContent(opCtx, request.SiteID)
			case resourcecli.WordPressVerifyContentAudit:
				response, err = owner.VerifyCoreContentAuditGround(opCtx, request.SiteID)
			case resourcecli.WordPressFormWebhook:
				response, err = owner.ConfigureFormWebhook(opCtx, request.SiteID, request.WebhookEnabled)
			default:
				return fmt.Errorf("unsupported WordPress operation %q", action)
			}
			if err != nil {
				return err
			}
			return writeN8NRuntimeResponse(deps.Stdout(ctx), response, request.JSON || format == cliout.FormatJSON)
		})
	}
	return commandtree.BuildHandlerMap(commandtree.BindSpecs(resourcecli.WordPressCommandSpecs(), items))
}

func newWordPressResourceOwner(controller *resources.Controller) (*wordpressresource.Owner, error) {
	manifestPath := filepath.Join(controller.Root, "resources", "wordpress", "resource.json")
	manifest, err := controller.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	if manifest.Name != "wordpress" || manifest.ManagedService == nil || !manifest.ManagedService.TaskScopedContainer {
		return nil, fmt.Errorf("WordPress resource manifest does not match the isolated owner contract")
	}
	imagesPath := filepath.Join(controller.Root, "resources", "wordpress", "images.json")
	images, err := wordpressresource.LoadImageSet(imagesPath)
	if err != nil {
		return nil, err
	}
	if manifest.Runtime.Image != images.Site.Reference {
		return nil, fmt.Errorf("WordPress resource runtime image does not match the pinned owner profile")
	}
	return wordpressresource.NewOwner(controller.Home, images), nil
}

func showResourceWordPressHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource wordpress <subcommand> [options]", "WordPress Site Workshop", resourcecli.WordPressCommandSpecs())
}

func resourceCLISyncHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.ResourceHandler[C] {
	return rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
		func(args []string) (resourcecli.CLISyncRequest, error) { return parseResourceCLISyncRequest(args) },
		func(ctx C, controller *resources.Controller, req resourcecli.CLISyncRequest) ([]resourcecli.CLISyncRow, error) {
			report, err := controller.DiscoverReport()
			if err != nil {
				return nil, err
			}
			rows := make([]resourcecli.CLISyncRow, 0, len(report.Items))
			for _, item := range report.Items {
				if !item.Enabled || !item.DeclaresCLI {
					continue
				}
				if item.CLIInstalled {
					rows = append(rows, resourcecli.CLISyncRow{Name: item.Name, Action: "skip", Reason: "cli_installed"})
					continue
				}
				if req.DryRun {
					rows = append(rows, resourcecli.CLISyncRow{Name: item.Name, Action: "install", Reason: item.CLIStateReason})
					continue
				}
				if deps.EnsureCLI == nil {
					return nil, fmt.Errorf("resource CLI installer is unavailable")
				}
				if err := deps.EnsureCLI(ctx, item.Name); err != nil {
					return nil, err
				}
				rows = append(rows, resourcecli.CLISyncRow{Name: item.Name, Action: "installed", Reason: item.CLIStateReason})
			}
			return rows, nil
		},
		resourcecli.WriteCLISync,
	)
}

func resourceUpstreamCheckHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.ResourceHandler[C] {
	return rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
		parseResourceUpstreamCheckRequest,
		func(ctx C, controller *resources.Controller, req resourcecli.UpstreamCheckRequest) (upstreamcheck.AggregateReport, error) {
			if req.All {
				operationCtx := rootcli.ResolveOperationContext(deps, ctx)
				liveness, err := runResourceLivenessCheck(operationCtx, controller, req)
				if err != nil {
					return upstreamcheck.AggregateReport{}, err
				}
				coding, ok := runUpstreamCheck(operationCtx, resourcecli.UpstreamCheckRequest{})
				if ok {
					liveness.Resources, liveness.Behind, liveness.Unknown = coding.Resources, coding.Behind, coding.Unknown
				}
				return liveness, nil
			}
			agg, ok := runUpstreamCheck(rootcli.ResolveOperationContext(deps, ctx), req)
			if !ok {
				return upstreamcheck.AggregateReport{}, rootcli.UsageErrorf(
					"resource upstream-check",
					"unknown coding-agent resource %q (known: %s)", req.Name, knownCodingAgentResourceNames())
			}
			return agg, nil
		},
		resourcecli.WriteUpstreamCheck,
	)
}

func buildResourceBlueprintCommandTable[C any](deps rootcli.HandlerDeps[C]) []commandtree.Spec[rootcli.ResourceHandler[C]] {
	handlerMap := map[resourcecli.BlueprintCommandID]rootcli.ResourceHandler[C]{
		resourcecli.BlueprintCommandList: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NoArgsRequest, error) { return parseResourceBlueprintListRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.NoArgsRequest) ([]resources.Blueprint, error) {
				_ = req
				items, err := newResourceCommandService(deps, ctx, controller).BlueprintList()
				if err != nil {
					return nil, err
				}
				return items, nil
			},
			resourcecli.WriteBlueprintList,
		),
		resourcecli.BlueprintCommandInfo: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NameRequest, error) { return parseResourceBlueprintInfoRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.NameRequest) (resources.Blueprint, error) {
				item, err := newResourceCommandService(deps, ctx, controller).BlueprintInfo(req.Name)
				if err != nil {
					return resources.Blueprint{}, err
				}
				return item, nil
			},
			resourcecli.WriteBlueprintInfo,
		),
		resourcecli.BlueprintCommandSearch: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.BlueprintSearchRequest, error) {
				return parseResourceBlueprintSearchRequest(args)
			},
			func(ctx C, controller *resources.Controller, req resourcecli.BlueprintSearchRequest) (resourceapp.BlueprintSearchResponse, error) {
				items, err := newResourceCommandService(deps, ctx, controller).BlueprintSearch(req.Query)
				if err != nil {
					return resourceapp.BlueprintSearchResponse{}, err
				}
				return resourceapp.BlueprintSearchResponse{Query: req.Query, Items: items}, nil
			},
			renderResourceBlueprintSearchResponse,
		),
		resourcecli.BlueprintCommandValidate: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NoArgsRequest, error) {
				return parseResourceBlueprintValidateRequest(args)
			},
			func(ctx C, controller *resources.Controller, req resourcecli.NoArgsRequest) (resources.BlueprintValidationReport, error) {
				_ = req
				report, err := newResourceCommandService(deps, ctx, controller).BlueprintValidate()
				if err != nil {
					return resources.BlueprintValidationReport{}, err
				}
				return report, nil
			},
			resourcecli.WriteBlueprintValidationReport,
		),
	}
	return commandtree.BindSpecs(resourcecli.BlueprintCommandSpecs(), handlerMap)
}

func buildResourceArchiveCommandTable[C any](deps rootcli.HandlerDeps[C]) []commandtree.Spec[rootcli.ResourceHandler[C]] {
	handlerMap := map[resourcecli.ArchiveCommandID]rootcli.ResourceHandler[C]{
		resourcecli.ArchiveCommandGC:           archiveGCCommand(deps, parseResourceArchiveGCRequest, (*resources.Controller).GarbageCollectDeprecatedArchives, "deprecated resource"),
		resourcecli.ArchiveCommandGCBlueprints: archiveGCCommand(deps, parseResourceArchiveBlueprintGCRequest, (*resources.Controller).GarbageCollectBlueprintArchives, "blueprint resource"),
	}
	return commandtree.BindSpecs(resourcecli.ArchiveCommandSpecs(), handlerMap)
}

func archiveGCCommand[C any](
	deps rootcli.HandlerDeps[C],
	parse func([]string) (resourcecli.NoArgsRequest, error),
	collect func(*resources.Controller, time.Time) (resources.ArchiveGCReport, error),
	label string,
) rootcli.ResourceHandler[C] {
	return rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat, parse,
		func(ctx C, controller *resources.Controller, _ resourcecli.NoArgsRequest) (resources.ArchiveGCReport, error) {
			report, err := collect(controller, TimeNowForArchiveGC())
			if err != nil {
				return resources.ArchiveGCReport{}, err
			}
			return report, nil
		},
		func(w io.Writer, format cliout.Format, report resources.ArchiveGCReport) error {
			return resourcecli.WriteArchiveGCReport(w, format, report, label)
		},
	)
}

func buildResourceSchemaCommandTable[C any](deps rootcli.HandlerDeps[C]) []commandtree.Spec[rootcli.ResourceHandler[C]] {
	handlerMap := map[resourcecli.SchemaCommandID]rootcli.ResourceHandler[C]{
		resourcecli.SchemaCommandValidate: resourceCommandWithFormat(deps, resourceSchemaRun(deps, parseResourceSchemaValidateRequest,
			resourceapp.Service.SchemaValidate,
			func(report resources.ResourceSchemaValidationReport) bool { return report.Passed },
			resourcecli.WriteSchemaValidationReport,
		)),
		resourcecli.SchemaCommandSync: resourceCommandWithFormat(deps, resourceSchemaRun(deps, parseResourceSchemaSyncRequest,
			resourceapp.Service.SchemaSync,
			func(report resources.ResourceSchemaSyncReport) bool { return report.Passed },
			resourcecli.WriteSchemaSyncReport,
		)),
	}
	return commandtree.BindSpecs(resourcecli.SchemaCommandSpecs(), handlerMap)
}

func allResourcesControlRun[C any](
	deps rootcli.HandlerDeps[C],
	run func(resourceapp.Service) (resourceapp.ControlReportResponse, error),
) func(C, *resources.Controller, resourcecli.NoArgsRequest) (resourceapp.ControlReportResponse, error) {
	return func(ctx C, controller *resources.Controller, _ resourcecli.NoArgsRequest) (resourceapp.ControlReportResponse, error) {
		return run(newResourceCommandService(deps, ctx, controller))
	}
}

func resourceSchemaRun[C any, Report any](
	deps rootcli.HandlerDeps[C],
	parse func([]string) (resourcecli.NoArgsRequest, error),
	run func(resourceapp.Service) (Report, error),
	passed func(Report) bool,
	render func(io.Writer, cliout.Format, Report) error,
) func(C, *resources.Controller, []string, cliout.Format) error {
	return func(ctx C, controller *resources.Controller, args []string, format cliout.Format) error {
		if _, err := parse(args); err != nil {
			return err
		}
		report, err := run(newResourceCommandService(deps, ctx, controller))
		if err != nil {
			return err
		}
		if err := render(deps.Stdout(ctx), format, report); err != nil {
			return err
		}
		if !passed(report) {
			return rootcli.ExitCodeError{Code: 1, Silent_: true}
		}
		return nil
	}
}

func buildResourceAccelerationCommandTable[C any](deps rootcli.HandlerDeps[C]) []commandtree.Spec[rootcli.ResourceHandler[C]] {
	return []commandtree.Spec[rootcli.ResourceHandler[C]]{
		{
			Name:    string(resourcecli.AccelerationCommandExplain),
			Summary: "Explain a resource's declared backends, host readiness and observed placement",
			Args:    commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "name", Required: true}}},
			Handler: resourceCommandWithFormat(deps, func(ctx C, controller *resources.Controller, args []string, format cliout.Format) error {
				if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
					return rootcli.UsageErrorf("resource acceleration explain", "resource acceleration explain requires exactly one resource name")
				}
				name := strings.TrimSpace(args[0])
				manifest, err := controller.LoadManifest(filepath.Join(controller.Root, "resources", name, "resource.json"))
				if err != nil {
					return err
				}
				explanation, err := controller.ExplainAcceleration(rootcli.ResolveOperationContext(deps, ctx), manifest)
				if err != nil {
					return err
				}
				return writeAccelerationExplanation(deps.Stdout(ctx), format, explanation)
			}),
		},
	}
}

// writeAccelerationExplanation renders one table an operator can read top to
// bottom: what was declared, what the host reaches, what was selected and why,
// where the process landed, and the command that repairs a failing row.
func writeAccelerationExplanation(w io.Writer, format cliout.Format, result resources.AccelerationExplanation) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, result) }, func(w io.Writer) error {
		_, _ = fmt.Fprintf(w, "Resource: %s\n", result.Resource)
		if len(result.Declared) == 0 {
			_, _ = fmt.Fprintln(w, "Declared backends: none (this resource does no accelerated work)")
		} else {
			_, _ = fmt.Fprintf(w, "Declared backends: %s (require: %s)\n", strings.Join(result.Declared, ", "), result.Require)
		}
		_, _ = fmt.Fprintf(w, "Host backends:     %s\n", strings.Join(result.HostBackends, ", "))
		_, _ = fmt.Fprintln(w, "Host facts:")
		for _, key := range slices.Sorted(maps.Keys(result.Facts)) {
			_, _ = fmt.Fprintf(w, "- %s=%s\n", key, result.Facts[key])
		}
		if len(result.Considered) > 0 {
			_, _ = fmt.Fprintln(w, "Backend verdicts:")
			for _, verdict := range result.Considered {
				mark := "unreachable"
				if verdict.Ready {
					mark = "ready"
				}
				_, _ = fmt.Fprintf(w, "- %-7s %-11s %s\n", verdict.Backend, mark, verdict.Reason)
			}
			_, _ = fmt.Fprintf(w, "Selected: %s\n", result.Selected)
		}
		if result.Placement != nil {
			_, _ = fmt.Fprintf(w, "Placement: declared=%s observed=%s state=%s\n", result.Placement.Declared, orUnknown(string(result.Placement.Observed)), result.Placement.State)
			_, _ = fmt.Fprintf(w, "  target: %s\n", result.Placement.Target)
			_, _ = fmt.Fprintf(w, "  reason: %s\n", result.Placement.Reason)
		} else if len(result.Declared) > 0 {
			_, _ = fmt.Fprintln(w, "Placement: not running, so there is nothing to verify")
		}
		if result.Claim != nil {
			_, _ = fmt.Fprintf(w, "Claim: %s preferred=%d floor=%d priority=%s\n", result.Claim.ResourceKind, result.Claim.PreferredBytes, result.Claim.FloorBytes, result.Claim.Priority)
		}
		if result.Remediation != "" {
			_, _ = fmt.Fprintf(w, "Remediation: %s\n", result.Remediation)
		}
		return nil
	})
}

func orUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}

func buildResourceAcquisitionCommandTable[C any](deps rootcli.HandlerDeps[C]) []commandtree.Spec[rootcli.ResourceHandler[C]] {
	return []commandtree.Spec[rootcli.ResourceHandler[C]]{
		{Name: string(resourcecli.AcquisitionCommandRuntimePlan), Summary: "Preview managed runtime disk needs", Args: resourcecli.AcquisitionRuntimePlanArgs(), Handler: resourceRuntimePlanHandler(deps)},
		{Name: string(resourcecli.AcquisitionCommandRuntimeProbe), Summary: "Qualify managed Python imports", Args: resourcecli.AcquisitionRuntimeProbeArgs(), Handler: resourceRuntimeProbeHandler(deps)},
		{Name: string(resourcecli.AcquisitionCommandComposeCandidate), Summary: "Prepare an uninstalled composed candidate", Args: resourcecli.AcquisitionComposeCandidateArgs(), Handler: resourceComposeCandidateHandler(deps)},
		{Name: string(resourcecli.AcquisitionCommandDataGroup), Summary: "Acquire one declared data group", Args: resourcecli.AcquisitionDataGroupArgs(), Handler: resourceDataGroupHandler(deps)},
		{Name: string(resourcecli.AcquisitionCommandModelCache), Summary: "Preview or apply owner-fenced model-cache retention", Args: resourcecli.AcquisitionModelCacheArgs(), Handler: resourceModelCacheHandler(deps)},
		{Name: string(resourcecli.AcquisitionCommandModelCacheArtifacts), Summary: "Preview or apply owner-fenced selective model artifact retention", Args: resourcecli.AcquisitionModelCacheArgs(), Handler: resourceModelCacheArtifactsHandler(deps)},
		{Name: string(resourcecli.AcquisitionCommandInspectData), Summary: "Inspect bounded upstream data with pinned Git identity", Args: resourcecli.AcquisitionInspectDataArgs(), Handler: resourceInspectDataHandler(deps)},
		{
			Name:    string(resourcecli.AcquisitionCommandExplain),
			Summary: "Explain host-fact acquisition target selection",
			Args:    commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "name", Required: true}}},
			Handler: resourceCommandWithFormat(deps, func(ctx C, controller *resources.Controller, args []string, format cliout.Format) error {
				if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
					return rootcli.UsageErrorf("resource acquisition explain", "resource acquisition explain requires exactly one resource name")
				}
				name := strings.TrimSpace(args[0])
				manifest, err := controller.LoadManifest(filepath.Join(controller.Root, "resources", name, "resource.json"))
				if err != nil {
					return err
				}
				snapshot, err := hostinventory.Collect(rootcli.ResolveOperationContext(deps, ctx))
				if err != nil {
					return fmt.Errorf("collect host facts: %w", err)
				}
				facts := controller.AcquisitionFactsWithOperatorPreference(rootcli.ResolveOperationContext(deps, ctx), snapshot.AcceleratorFacts())
				result := resourceapp.AcquisitionExplanation{
					Resource:       name,
					Facts:          facts,
					FactProvenance: acquisitionFactProvenance(snapshot),
				}
				if manifest.ManagedService != nil && manifest.ManagedService.Acquisition != nil {
					result.Acquisition = manifest.ManagedService.Acquisition
					result.Resolution = manifest.ManagedService.Acquisition.Explain(facts)
					selected, err := manifest.ManagedService.Acquisition.Resolve(facts)
					if err == nil && len(selected.Compose) > 0 {
						result.ComposeCache, err = resources.PreviewComposeCache(rootcli.ResolveOperationContext(deps, ctx), name, selected, filepath.Join(controller.Root, "resources", name))
						if err != nil {
							return err
						}
					}
					if verdict, ok := controller.StagedArtifactClosure(manifest); ok {
						result.Closure = &verdict
					}
				}
				return writeResourceAcquisitionExplanation(deps.Stdout(ctx), format, result)
			}),
		},
		{Name: string(resourcecli.AcquisitionCommandPrune), Summary: "Preview or apply managed-resource artifact version retention", Args: resourcecli.AcquisitionPruneArgs(), Handler: resourceArtifactPruneHandler(deps)},
	}
}

func showResourceHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource <subcommand> [options]", "Resource Management", resourcecli.CommandSpecs())
	fmt.Fprintln(w, "\nShared MCP catalog: vrooli resource mcp status [--check-updates] (see `vrooli mcp help` for management commands)")
}

func resourceCommandWithFormat[C any](
	deps rootcli.HandlerDeps[C],
	run func(C, *resources.Controller, []string, cliout.Format) error,
) rootcli.ResourceHandler[C] {
	return func(ctx C, controller *resources.Controller, args []string) error {
		format, err := deps.OutputFormat(ctx)
		if err != nil {
			return err
		}
		return run(ctx, controller, args, format)
	}
}
