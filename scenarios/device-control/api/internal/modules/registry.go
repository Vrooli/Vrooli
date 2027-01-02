// Package modules is the single registration point for the scenario's
// API modules' static metadata. Both api/main.go and
// api/cmd/gen-endpoints/main.go import this package to enumerate
// domains uniformly.
//
// The runtime Module(...) constructors stay inline in main.go's
// server.New(...) call — they need live deps (db handle, clock, logger)
// and abstracting them is needless ceremony. This package only handles
// the static side: the Endpoints slice each handler exports for
// codegen, and the Schema() function each handler re-exports for
// EnsureSchemas.
//
// Adding a domain: add two lines below — one in AllEndpoints, one in
// AllSchemas. The runtime constructor lands in main.go's server.New
// call as a third line. Three central lines per new domain, no other
// central registry mutations.
package modules

import (
	internalbenchmarks "github.com/vrooli/vrooli/scenarios/device-control/api/internal/benchmarks"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/setups"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/surfaces"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench"

	benchmarksH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/benchmarks"
	bluetoothH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/bluetooth"
	capsH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/capabilities"
	controlH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/control"
	deviceTypesH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceTypes"
	deviceworkspaceH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceworkspace"
	liveH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/live"
	packsH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/packs"

	apidb "github.com/vrooli/api-core/database"
	agentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents"
	agentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents/agents_v1connect"
	authv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/auth"
	authconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/auth/auth_v1connect"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	devicesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	evidencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/evidence"
	evidenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/evidence/evidence_v1connect"
	flowsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/flows"
	flowsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/flows/flows_v1connect"
	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/sessions"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/sessions/sessions_v1connect"
	strategiesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/strategies"
	strategiesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/strategies/strategies_v1connect"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"google.golang.org/protobuf/reflect/protoreflect"

	healthH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/health"
	lifecycleH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/lifecycle"
	localdb "github.com/vrooli/vrooli/scenarios/device-control/api/internal/database"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, capsH.Endpoints...)
	out = append(out, benchmarksH.Endpoints...)
	out = append(out, controlH.Endpoints...)
	out = append(out, deviceworkspaceH.Endpoints...)
	out = append(out, deviceworkspaceH.HistoryEndpoints...)
	out = append(out, deviceworkspaceH.AgentEndpoints...)
	out = append(out, surfaces.Endpoints...)
	out = append(out, verification.Endpoints...)
	out = append(out, packsH.Endpoints...)
	out = append(out, bluetoothH.Endpoints...)
	out = append(out, deviceTypesH.Endpoints...)
	out = append(out, workbench.Endpoints...)
	out = append(out, browserEndpoints()...)
	out = append(out, liveH.Endpoints...)
	out = append(out,
		module.EndpointDescriptor{ID: "auth_rpc_list", Path: authconnect.AuthenticationServiceListProfilesProcedure, Method: "POST", Summary: "List authentication profiles", Category: "auth"},
		module.EndpointDescriptor{ID: "auth_rpc_get", Path: authconnect.AuthenticationServiceGetProfileProcedure, Method: "POST", Summary: "Get authentication profile", Category: "auth"},
		module.EndpointDescriptor{ID: "auth_rpc_create", Path: authconnect.AuthenticationServiceCreateProfileProcedure, Method: "POST", Summary: "Create authentication profile", Category: "auth"},
		module.EndpointDescriptor{ID: "auth_rpc_update", Path: authconnect.AuthenticationServiceUpdateProfileProcedure, Method: "POST", Summary: "Update authentication profile", Category: "auth"},
		module.EndpointDescriptor{ID: "auth_rpc_revoke", Path: authconnect.AuthenticationServiceRevokeProfileProcedure, Method: "POST", Summary: "Revoke authentication profile", Category: "auth"},
		module.EndpointDescriptor{ID: "auth_rpc_test", Path: authconnect.AuthenticationServiceTestProfileProcedure, Method: "POST", Summary: "Test authentication profile", Category: "auth"},
		module.EndpointDescriptor{ID: "auth_rpc_unlock", Path: authconnect.AuthenticationServiceUnlockDeviceProcedure, Method: "POST", Summary: "Unlock a device", Category: "auth"},
		module.EndpointDescriptor{ID: "agents_rpc_start", Path: agentsconnect.AgentServiceStartAgentProcedure, Method: "POST", Summary: "Start a bounded owner-controlled device agent run", Category: "agents"},
		module.EndpointDescriptor{ID: "device_rpc_list", Path: devicesconnect.DeviceServiceListDevicesProcedure, Method: "POST", Summary: "List devices", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_connect", Path: devicesconnect.DeviceServiceConnectDeviceProcedure, Method: "POST", Summary: "Show device onboarding", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_reconnect", Path: devicesconnect.DeviceServiceReconnectDeviceProcedure, Method: "POST", Summary: "Reconnect a wireless device", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_volume", Path: devicesconnect.DeviceServiceExecuteVolumeProcedure, Method: "POST", Summary: "Execute semantic volume operation", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_capture", Path: devicesconnect.DeviceServiceCaptureDeviceProcedure, Method: "POST", Summary: "Capture a screenshot or recording of a named device in one call", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_launch_app", Path: devicesconnect.DeviceServiceLaunchAppProcedure, Method: "POST", Summary: "Open an app by name or package and verify the foreground", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_install_app", Path: devicesconnect.DeviceServiceInstallAppProcedure, Method: "POST", Summary: "Install a local APK on a phone, verify it, and optionally open and screenshot it", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_inspect", Path: devicesconnect.DeviceServiceInspectDeviceProcedure, Method: "POST", Summary: "Inspect device hardware and runtime", Description: "Read bounded hardware, storage, active WebView, and default Home facts without device writes.", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_system_inventory", Path: devicesconnect.DeviceServiceInspectSystemInventoryProcedure, Method: "POST", Summary: "Read device system inventory", Description: "With a device lease, return bounded CPU, memory, storage, and installed package facts plus an audit receipt.", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_plan", Path: devicesconnect.DeviceServicePlanDeviceProcedure, Method: "POST", Summary: "Resolve a goal to the cheapest deterministic route before inference", Description: "Read-only route selection: returns the route the bounded agent would take first, its cost, and the observation a non-deterministic goal needs. Takes no lease.", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_run", Path: devicesconnect.DeviceServiceRunDeviceProcedure, Method: "POST", Summary: "Execute a goal by its cheapest deterministic route in one call", Description: "Runs the plan's deterministic route as one step through the flow owner, or reports the observation the goal needs. Never spends inference.", Category: "devices"},
		module.EndpointDescriptor{ID: "device_rpc_surface", Path: devicesconnect.DeviceServiceSurfaceDeviceProcedure, Method: "POST", Summary: "Read one device's full capability and observation surface", Description: "One read of a device's executable steps, observation modalities, every gap with its fix and the live channels it can follow now, plus optional live state. Read-only; no lease.", Category: "devices"},
		module.EndpointDescriptor{ID: "strategy_rpc_list", Path: strategiesconnect.StrategyServiceListStrategiesProcedure, Method: "POST", Summary: "List strategies", Category: "strategies"},
		module.EndpointDescriptor{ID: "strategy_rpc_verify", Path: strategiesconnect.StrategyServiceVerifyStrategyProcedure, Method: "POST", Summary: "Verify strategy", Category: "strategies"},
		module.EndpointDescriptor{ID: "strategy_rpc_operations", Path: strategiesconnect.StrategyServiceListOperationsProcedure, Method: "POST", Summary: "List the native step-kind catalog", Category: "strategies"},
		module.EndpointDescriptor{ID: "strategy_rpc_observations", Path: strategiesconnect.StrategyServiceListObservationsProcedure, Method: "POST", Summary: "List the observation catalog", Category: "strategies"},
		module.EndpointDescriptor{ID: "strategy_rpc_components", Path: strategiesconnect.StrategyServiceListComponentsProcedure, Method: "POST", Summary: "List host component readiness and guided actions", Category: "strategies"},
		module.EndpointDescriptor{ID: "strategy_rpc_actions", Path: strategiesconnect.StrategyServiceListActionsProcedure, Method: "POST", Summary: "List the shared onboarding and component action catalog", Category: "strategies"},
		module.EndpointDescriptor{ID: "strategy_rpc_component_action", Path: strategiesconnect.StrategyServiceRunComponentActionProcedure, Method: "POST", Summary: "Run one declared host-component lifecycle action", Category: "strategies"},
		module.EndpointDescriptor{ID: "session_rpc_list", Path: sessionsconnect.SessionServiceListSessionsProcedure, Method: "POST", Summary: "List sessions", Category: "sessions"},
		module.EndpointDescriptor{ID: "session_rpc_acquire", Path: sessionsconnect.SessionServiceAcquireSessionProcedure, Method: "POST", Summary: "Acquire session", Category: "sessions"},
		module.EndpointDescriptor{ID: "session_rpc_kill", Path: sessionsconnect.SessionServiceKillSessionProcedure, Method: "POST", Summary: "Kill session", Category: "sessions"},
		module.EndpointDescriptor{ID: "session_rpc_release", Path: sessionsconnect.SessionServiceReleaseSessionProcedure, Method: "POST", Summary: "Release session", Category: "sessions"},
		module.EndpointDescriptor{ID: "flow_rpc_validate", Path: flowsconnect.FlowServiceValidateFlowProcedure, Method: "POST", Summary: "Validate flow", Category: "flows"},
		module.EndpointDescriptor{ID: "flow_rpc_run", Path: flowsconnect.FlowServiceRunFlowProcedure, Method: "POST", Summary: "Run flow", Category: "flows"},
		module.EndpointDescriptor{ID: "flow_rpc_list_saved", Path: flowsconnect.FlowServiceListSavedFlowsProcedure, Method: "POST", Summary: "ListSavedFlows", Category: "flows"},
		module.EndpointDescriptor{ID: "flow_rpc_get_saved", Path: flowsconnect.FlowServiceGetSavedFlowProcedure, Method: "POST", Summary: "GetSavedFlow", Category: "flows"},
		module.EndpointDescriptor{ID: "flow_rpc_save_validated", Path: flowsconnect.FlowServiceSaveValidatedFlowProcedure, Method: "POST", Summary: "SaveValidatedFlow", Category: "flows"},
		module.EndpointDescriptor{ID: "flow_rpc_replay", Path: flowsconnect.FlowServiceRunSavedFlowProcedure, Method: "POST", Summary: "RunSavedFlow", Category: "flows"},
		module.EndpointDescriptor{ID: "evidence_rpc_list", Path: evidenceconnect.EvidenceServiceListAuditProcedure, Method: "POST", Summary: "List audit", Category: "evidence"},
	)
	return out
}

// ProtoFileEntry pairs a domain module's name with the proto
// FileDescriptor whose RPCs that module exposes via Connect-RPC. The
// global parity test in registry_test.go walks every entry and asserts
// each rpc method in the FileDescriptor has exactly one matching
// EndpointDescriptor in AllEndpoints().
//
// Adding a Connect-RPC domain: append one line below. The global parity
// test then covers it automatically — there is no per-domain parity
// test to write.
//
// REST-exception-only domains (none in the template today) are simply
// not listed here; the global test never inspects them, and the
// gen-endpoints validateTransport pass enforces their RESTException
// tags at codegen time.
type ProtoFileEntry struct {
	Module string
	File   protoreflect.FileDescriptor
}

// AllProtoFiles returns the proto FileDescriptor backing each
// Connect-mounted domain module, in registration order.
func AllProtoFiles() []ProtoFileEntry {
	return append([]ProtoFileEntry{
		{Module: "auth", File: authv1.File_device_control_v1_auth_auth_proto},
		{Module: "agents", File: agentsv1.File_device_control_v1_agents_agents_proto},
		{Module: "devices", File: devicesv1.File_device_control_v1_devices_devices_proto},
		{Module: "strategies", File: strategiesv1.File_device_control_v1_strategies_strategies_proto},
		{Module: "sessions", File: sessionsv1.File_device_control_v1_sessions_sessions_proto},
		{Module: "flows", File: flowsv1.File_device_control_v1_flows_flows_proto},
		{Module: "evidence", File: evidencev1.File_device_control_v1_evidence_evidence_proto},
		{Module: "live-changes", File: livechangev1.File_live_change_v1_change_feed_proto},
	}, browserProtocols...)
}

// AllSchemas returns every domain's schema provider plus the system
// schema (always first; cross-cutting infrastructure runs before any
// domain table). Consumed by main.go's database.EnsureSchemas call.
//
// Order matters: system → health → … (domains alphabetical).
// Postgres scenarios that put `CREATE EXTENSION ...` in system.sql rely
// on system running before any domain that references the extension.
func AllSchemas() []apidb.SchemaProvider {
	return []apidb.SchemaProvider{
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(healthH.Schema),
		apidb.SchemaProviderFunc(lifecycleH.Schema),
		apidb.SchemaProviderFunc(internalbenchmarks.Schema),
		apidb.SchemaProviderFunc(surfaces.Schema),
		apidb.SchemaProviderFunc(verification.Schema),
		apidb.SchemaProviderFunc(workbench.Schema),
		apidb.SchemaProviderFunc(setups.Schema),
	}
}
