package resourcehandlers

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	resourceapp "github.com/vrooli/vrooli/internal/app/resource"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/topcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/resources"
	n8nresource "github.com/vrooli/vrooli/internal/resources/n8n"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
)

var TimeNowForArchiveGC = func() time.Time {
	return time.Now().UTC()
}

// enforceHostRequirementsFn runs runtime.Enforce before mutating resource
// operations (install/start/restart). Tests may override it with a stub.
var enforceHostRequirementsFn = vrooliruntime.Enforce

// actionsRequiringHostRequirements enumerates CLI actions that must ensure
// declared tools/safeguards are present before the resource runs.
var actionsRequiringHostRequirements = map[string]struct{}{
	"install": {},
	"start":   {},
	"restart": {},
}

func RootHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return rootHandlerWithCommands(deps, buildResourceCommandHandlers(deps))
}

func rootHandlerWithCommands[C any](deps rootcli.HandlerDeps[C], commandHandlers map[string]rootcli.ResourceHandler[C]) rootcli.Handler[C] {
	return func(ctx C, args []string) error {
		if len(args) == 0 || (len(args) == 1 && topcli.ListOrHelpWithoutRoot(args)) {
			showResourceHelp(deps.Stdout(ctx))
			return nil
		}
		// Shared MCP inventory belongs to the root CLI's MCP authority. Let
		// application contexts that expose it delegate the read-only resource
		// alias before constructing the resource controller.
		if args[0] == "mcp" {
			if handler, ok := any(ctx).(interface {
				HandleResourceMCP([]string) error
			}); ok {
				return handler.HandleResourceMCP(args[1:])
			}
		}
		controller, err := deps.ResourceController(ctx)
		if err != nil {
			return err
		}
		return runResourceSubcommandSet(ctx, controller, args, showResourceHelp, "resource", commandHandlers, deps.Stdout)
	}
}

func buildResourceCommandHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	resourceCommandTable := buildResourceCommandTable(deps)
	return commandtree.BuildHandlerMap(resourceCommandTable)
}

func buildResourceBlueprintCommandHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	resourceBlueprintCommandTable := buildResourceBlueprintCommandTable(deps)
	return commandtree.BuildHandlerMap(resourceBlueprintCommandTable)
}

func buildResourceArchiveCommandHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	resourceArchiveCommandTable := buildResourceArchiveCommandTable(deps)
	return commandtree.BuildHandlerMap(resourceArchiveCommandTable)
}

func buildResourceSchemaCommandHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	resourceSchemaCommandTable := buildResourceSchemaCommandTable(deps)
	return commandtree.BuildHandlerMap(resourceSchemaCommandTable)
}

func buildResourceAcquisitionCommandHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	return commandtree.BuildHandlerMap(buildResourceAcquisitionCommandTable(deps))
}

func buildResourceAccelerationCommandHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	return commandtree.BuildHandlerMap(buildResourceAccelerationCommandTable(deps))
}

func buildResourceCommandTable[C any](deps rootcli.HandlerDeps[C]) []commandtree.Spec[rootcli.ResourceHandler[C]] {
	handlerMap := map[resourcecli.CommandID]rootcli.ResourceHandler[C]{
		resourcecli.CommandList: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NoArgsRequest, error) { return parseResourceListRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.NoArgsRequest) (resourceapp.ListResponse, error) {
				_ = req
				resp, err := newResourceCommandService(deps, ctx, controller).List()
				if err != nil {
					return resourceapp.ListResponse{}, err
				}
				return resp, nil
			},
			renderResourceListResponse,
		),
		resourcecli.CommandCensus: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NoArgsRequest, error) { return parseResourceCensusRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.NoArgsRequest) ([]resources.CensusRow, error) {
				_ = req
				return controller.Census()
			},
			resourcecli.WriteCensus,
		),
		resourcecli.CommandScaffold: func(ctx C, controller *resources.Controller, args []string) error {
			req, err := resourcecli.ParseScaffoldRequest(args)
			if err != nil {
				return err
			}
			return controller.Scaffold(req.Name, req.Driver)
		},
		resourcecli.CommandCLISync: resourceCLISyncHandler(deps),
		resourcecli.CommandStatus: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.StatusRequest, error) { return parseResourceStatusRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.StatusRequest) (resourceapp.StatusResponse, error) {
				if req.HealthOnly {
					controller = controller.ForHealthObservation()
				}
				if err := ensureNamedResourceCLI(deps, ctx, req.Name); err != nil {
					return resourceapp.StatusResponse{}, err
				}
				resp, err := newResourceCommandService(deps, ctx, controller).Status(req.Name, req.Fast)
				if err != nil {
					return resourceapp.StatusResponse{}, err
				}
				return resp, nil
			},
			renderResourceStatusResponse,
		),
		resourcecli.CommandValidate: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.ValidateRequest, error) { return parseResourceValidateRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.ValidateRequest) (resources.ResourceValidationReport, error) {
				report, err := newResourceCommandService(deps, ctx, controller).Validate(req.Name)
				if err != nil {
					return resources.ResourceValidationReport{}, err
				}
				return report, nil
			},
			renderResourceValidateResponse,
		),
		resourcecli.CommandInstall:   installResourceHandler(deps),
		resourcecli.CommandUninstall: singleResourceControlHandler(deps, "uninstall"),
		resourcecli.CommandStart:     singleResourceControlHandler(deps, "start"),
		resourcecli.CommandRestart:   singleResourceControlHandler(deps, "restart"),
		resourcecli.CommandStop:      singleResourceControlHandler(deps, "stop"),
		resourcecli.CommandLogs:      singleResourceControlHandler(deps, "logs"),
		resourcecli.CommandStartAll: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			parseResourceStartAllRequest,
			allResourcesControlRun(deps, resourceapp.Service.StartAll),
			renderResourceControlReportResponse,
		),
		resourcecli.CommandStopAll: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			parseResourceStopAllRequest,
			allResourcesControlRun(deps, resourceapp.Service.StopAll),
			renderResourceControlReportResponse,
		),
		resourcecli.CommandEnable:  resourceToggleHandler(deps, true),
		resourcecli.CommandDisable: resourceToggleHandler(deps, false),
		resourcecli.CommandInfo: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NameRequest, error) { return parseResourceInfoRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.NameRequest) (resources.Status, error) {
				if err := ensureNamedResourceCLI(deps, ctx, req.Name); err != nil {
					return resources.Status{}, err
				}
				item, err := newResourceCommandService(deps, ctx, controller).Info(req.Name)
				if err != nil {
					return resources.Status{}, err
				}
				return item, nil
			},
			resourcecli.WriteInfo,
		),
		resourcecli.CommandUpstreamCheck: resourceUpstreamCheckHandler(deps),
		resourcecli.CommandUpdate:        resourceUpdateByOwnerHandler(deps, false),
		resourcecli.CommandUpdateCheck:   resourceUpdateByOwnerHandler(deps, true),
		resourcecli.CommandDeprecate: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NameRequest, error) { return parseResourceDeprecateRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.NameRequest) (resources.DeprecationReport, error) {
				report, err := newResourceCommandService(deps, ctx, controller).Deprecate(req.Name)
				if err != nil {
					return resources.DeprecationReport{}, err
				}
				return report, nil
			},
			resourcecli.WriteDeprecationReport,
		),
		resourcecli.CommandListDeprecated: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NoArgsRequest, error) {
				return parseResourceListDeprecatedRequest(args)
			},
			func(ctx C, controller *resources.Controller, req resourcecli.NoArgsRequest) ([]resources.DeprecatedResource, error) {
				_ = req
				items, err := newResourceCommandService(deps, ctx, controller).ListDeprecated()
				if err != nil {
					return nil, err
				}
				return items, nil
			},
			resourcecli.WriteDeprecatedList,
		),
		resourcecli.CommandArchiveToBlueprint: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NameRequest, error) {
				return parseResourceArchiveToBlueprintRequest(args)
			},
			func(ctx C, controller *resources.Controller, req resourcecli.NameRequest) (resources.BlueprintArchiveReport, error) {
				report, err := newResourceCommandService(deps, ctx, controller).ArchiveToBlueprint(req.Name)
				if err != nil {
					return resources.BlueprintArchiveReport{}, err
				}
				return report, nil
			},
			resourcecli.WriteBlueprintArchiveReport,
		),
		resourcecli.CommandListBlueprintArchived: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NoArgsRequest, error) {
				return parseResourceListBlueprintArchivedRequest(args)
			},
			func(ctx C, controller *resources.Controller, req resourcecli.NoArgsRequest) ([]resources.BlueprintArchivedResource, error) {
				_ = req
				items, err := newResourceCommandService(deps, ctx, controller).ListBlueprintArchived()
				if err != nil {
					return nil, err
				}
				return items, nil
			},
			resourcecli.WriteBlueprintArchivedList,
		),
		resourcecli.CommandRestore: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NameRequest, error) { return parseResourceRestoreRequest(args) },
			func(ctx C, controller *resources.Controller, req resourcecli.NameRequest) (resources.RestoreReport, error) {
				report, err := newResourceCommandService(deps, ctx, controller).Restore(req.Name)
				if err != nil {
					return resources.RestoreReport{}, err
				}
				return report, nil
			},
			resourcecli.WriteRestoreReport,
		),
		resourcecli.CommandRestoreBlueprint: rootcli.BindResourceCommand(deps.Stdout, deps.OutputFormat,
			func(args []string) (resourcecli.NameRequest, error) {
				return parseResourceRestoreBlueprintRequest(args)
			},
			func(ctx C, controller *resources.Controller, req resourcecli.NameRequest) (resources.BlueprintRestoreReport, error) {
				report, err := newResourceCommandService(deps, ctx, controller).RestoreBlueprint(req.Name)
				if err != nil {
					return resources.BlueprintRestoreReport{}, err
				}
				return report, nil
			},
			resourcecli.WriteBlueprintRestoreReport,
		),
		resourcecli.CommandArchive: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceArchiveHelp, "resource archive", buildResourceArchiveCommandHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandBlueprint: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceBlueprintHelp, "resource blueprint", buildResourceBlueprintCommandHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandSchema: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceSchemaHelp, "resource schema", buildResourceSchemaCommandHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandAcquisition: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceAcquisitionHelp, "resource acquisition", buildResourceAcquisitionCommandHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandAcceleration: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceAccelerationHelp, "resource acceleration", buildResourceAccelerationCommandHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandSource: func(ctx C, controller *resources.Controller, args []string) error {
			if len(args) != 2 || strings.TrimSpace(args[0]) == "" {
				return rootcli.UsageErrorf("resource source", "usage: vrooli resource source <resource> <managed|host>")
			}
			choice, err := controller.SetManagedServiceSource(rootcli.ResolveOperationContext(deps, ctx), strings.TrimSpace(args[0]), strings.TrimSpace(args[1]))
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(deps.Stdout(ctx), "Selected %s source for %s", choice.Mode, strings.TrimSpace(args[0]))
			if choice.Mode == operatorstate.ResourceSourceHost {
				_, _ = fmt.Fprintf(deps.Stdout(ctx), " (%s, version %s, sha256 %s)", choice.Executable, choice.Version, choice.SHA256)
			}
			if err == nil {
				_, err = fmt.Fprintln(deps.Stdout(ctx))
			}
			return err
		},
		resourcecli.CommandN8N: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceN8NHelp, "resource n8n", buildResourceN8NCommandHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandWordPress: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceWordPressHelp, "resource wordpress", buildResourceWordPressHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandOpenEMR: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceOpenEMRHelp, "resource openemr", buildResourceOpenEMRHandlers(deps), deps.Stdout)
		},
		resourcecli.CommandBahmniLite: func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceBahmniLiteHelp, "resource bahmni-lite", buildResourceBahmniLiteHandlers(deps), deps.Stdout)
		},
	}
	return commandtree.BindSpecs(resourcecli.CommandSpecs(), handlerMap)
}

func buildResourceN8NCommandHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	return map[string]rootcli.ResourceHandler[C]{
		"runtime": func(ctx C, controller *resources.Controller, args []string) error {
			return runResourceSubcommandSet(ctx, controller, args, showResourceN8NRuntimeHelp, "resource n8n runtime", buildResourceN8NRuntimeHandlers(deps), deps.Stdout)
		},
	}
}

func buildResourceN8NRuntimeHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	items := map[resourcecli.N8NRuntimeCommandID]rootcli.ResourceHandler[C]{}
	for _, spec := range resourcecli.N8NRuntimeCommandSpecs() {
		action := spec.Handler
		items[action] = resourceCommandWithFormat(deps, func(ctx C, controller *resources.Controller, args []string, format cliout.Format) error {
			request, err := resourcecli.ParseN8NRuntimeRequest(action, args)
			if err != nil {
				return err
			}
			var workflowJSON []byte
			var httpMockJSON []byte
			var virtualAPIJSON []byte
			var webhookEventJSON []byte
			if action == resourcecli.N8NRuntimeImportWorkflow {
				var input io.Reader
				if deps.Stdin != nil {
					input = deps.Stdin(ctx)
				}
				workflowJSON, err = resourcecli.ReadN8NWorkflowInput(input)
				if err != nil {
					return err
				}
			}
			if action == resourcecli.N8NRuntimeCompanionStartHTTPMock {
				var input io.Reader
				if deps.Stdin != nil {
					input = deps.Stdin(ctx)
				}
				httpMockJSON, err = resourcecli.ReadN8NHTTPMockInput(input)
				if err != nil {
					return err
				}
			}
			if action == resourcecli.N8NRuntimeVirtualAPIStart {
				var input io.Reader
				if deps.Stdin != nil {
					input = deps.Stdin(ctx)
				}
				virtualAPIJSON, err = resourcecli.ReadN8NVirtualAPIInput(input)
				if err != nil {
					return err
				}
			}
			if action == resourcecli.N8NRuntimeDispatchWebhookEvent {
				var input io.Reader
				if deps.Stdin != nil {
					input = deps.Stdin(ctx)
				}
				webhookEventJSON, err = resourcecli.ReadN8NWebhookEventInput(input)
				if err != nil {
					return err
				}
			}
			owner, err := newN8NResourceOwner(controller)
			if err != nil {
				return err
			}
			operationCtx := rootcli.ResolveOperationContext(deps, ctx)
			var response any
			switch action {
			case resourcecli.N8NRuntimeAcquire:
				response, err = owner.AcquireImage(operationCtx)
			case resourcecli.N8NRuntimeStart:
				response, err = owner.Start(operationCtx, request.SandboxID)
			case resourcecli.N8NRuntimeStatus:
				response, err = owner.Status(operationCtx, request.SandboxID)
			case resourcecli.N8NRuntimeAttachCompanion:
				response, err = owner.AttachCompanion(operationCtx, request.SandboxID, request.RuntimeID, request.CompanionRuntimeID)
			case resourcecli.N8NRuntimeDetachCompanion:
				response, err = owner.DetachCompanion(operationCtx, request.SandboxID, request.RuntimeID, request.CompanionRuntimeID)
			case resourcecli.N8NRuntimeCompanionStart:
				response, err = owner.StartSyntheticPostgres(operationCtx, request.SandboxID, request.CompanionName, request.ServiceVersion, request.Database)
			case resourcecli.N8NRuntimeCompanionStop:
				err = owner.StopSyntheticPostgres(operationCtx, request.SandboxID, request.CompanionRuntimeID)
				response = map[string]string{"sandboxId": request.SandboxID, "companionRuntimeId": request.CompanionRuntimeID, "status": "stopped"}
			case resourcecli.N8NRuntimeCompanionStartHTTPMock:
				response, err = owner.StartHTTPMock(operationCtx, request.SandboxID, httpMockJSON)
			case resourcecli.N8NRuntimeCompanionStopHTTPMock:
				response, err = owner.StopHTTPMock(operationCtx, request.SandboxID, request.CompanionRuntimeID)
			case resourcecli.N8NRuntimeCompanionRouteHits:
				response, err = owner.ReadHTTPMockRouteHits(operationCtx, request.SandboxID, request.CompanionRuntimeID)
			case resourcecli.N8NRuntimeVirtualAPIStart:
				response, err = owner.StartVirtualAPIContract(operationCtx, request.SandboxID, virtualAPIJSON)
			case resourcecli.N8NRuntimeVirtualAPIStop:
				response, err = owner.StopVirtualAPI(operationCtx, request.SandboxID, request.CompanionRuntimeID)
			case resourcecli.N8NRuntimeVirtualAPIHits:
				response, err = owner.ReadVirtualAPIHits(operationCtx, request.SandboxID, request.CompanionRuntimeID)
			case resourcecli.N8NRuntimeStop:
				response, err = owner.Stop(operationCtx, request.SandboxID, request.RuntimeID)
			case resourcecli.N8NRuntimeImportWorkflow:
				response, err = owner.ImportSyntheticWorkflow(operationCtx, request.SandboxID, request.RuntimeID, n8nresource.SyntheticWorkflowImport{
					OperationID: request.OperationID, JSON: workflowJSON, PostgresCompanionRuntimeID: request.PostgresCompanionRuntimeID,
				})
				if err != nil {
					if receipt, ok := response.(n8nresource.WorkflowImportReceipt); ok {
						err = n8nWorkflowImportFailure(receipt, err)
					}
				}
			case resourcecli.N8NRuntimeExecuteWorkflow:
				response, err = owner.ExecuteSyntheticWorkflow(operationCtx, request.SandboxID, request.RuntimeID, request.OperationID)
				if err != nil {
					if receipt, ok := response.(n8nresource.WorkflowExecutionReceipt); ok {
						err = n8nWorkflowExecutionFailure(receipt, err)
					}
				}
			case resourcecli.N8NRuntimeExecuteManualWorkflow:
				response, err = owner.ExecuteSyntheticManualWorkflow(operationCtx, request.SandboxID, request.RuntimeID, request.OperationID)
				if err != nil {
					if receipt, ok := response.(n8nresource.ManualWorkflowExecutionReceipt); ok {
						err = n8nManualExecutionFailure(receipt, err)
					}
				}
			case resourcecli.N8NRuntimeDispatchWebhookEvent:
				response, err = owner.DispatchSyntheticWebhook(operationCtx, request.SandboxID, request.RuntimeID, request.OperationID, webhookEventJSON)
				if err != nil {
					if receipt, ok := response.(n8nresource.SyntheticWebhookReceipt); ok {
						err = n8nWebhookDispatchFailure(receipt, err)
					}
				}
			default:
				return fmt.Errorf("unsupported n8n runtime operation %q", action)
			}
			if err != nil {
				return err
			}
			if action == resourcecli.N8NRuntimeCompanionStartHTTPMock || action == resourcecli.N8NRuntimeCompanionStopHTTPMock || action == resourcecli.N8NRuntimeCompanionRouteHits {
				encoded, err := json.Marshal(response)
				if err != nil {
					return fmt.Errorf("encode n8n HTTP mock response: %w", err)
				}
				bound := n8nresource.HTTPMockOutputBound()
				if action == resourcecli.N8NRuntimeCompanionRouteHits {
					bound = n8nresource.HTTPMockHitsOutputBound()
				}
				if len(encoded)+1 > bound {
					return fmt.Errorf("n8n HTTP mock response exceeds %d bytes", bound)
				}
			}
			if action == resourcecli.N8NRuntimeVirtualAPIStart || action == resourcecli.N8NRuntimeVirtualAPIStop || action == resourcecli.N8NRuntimeVirtualAPIHits {
				encoded, err := json.Marshal(response)
				if err != nil {
					return fmt.Errorf("encode n8n virtual API response: %w", err)
				}
				bound := 1 << 20
				if len(encoded)+1 > bound {
					return fmt.Errorf("n8n virtual API response exceeds %d bytes", bound)
				}
			}
			return writeN8NRuntimeResponse(deps.Stdout(ctx), response, request.JSON || format == cliout.FormatJSON)
		})
	}
	return commandtree.BuildHandlerMap(commandtree.BindSpecs(resourcecli.N8NRuntimeCommandSpecs(), items))
}
