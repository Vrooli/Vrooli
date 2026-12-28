package control

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appstorage"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
)

type ModuleDeps struct{ Service *internal.Service }

func Module(s *internal.Service) module.Module {
	return ModuleWithGatewayCreditCaller(s, nil)
}

// ModuleWithGatewayCreditCaller installs a process-owned LPBS scenario identity
// resolver. The token is resolved only for Vrooli-credit agent runs and is
// never accepted from the public request body.
func ModuleWithGatewayCreditCaller(s *internal.Service, resolve func(context.Context) (string, error)) module.Module {
	return ModuleWithAgentAuthority(s, resolve, nil)
}

// ModuleWithAgentAuthority installs the owner verifier used for Agent Manager
// initiated device-agent runs. The verifier is invoked again at each effect.
func ModuleWithAgentAuthority(s *internal.Service, resolve func(context.Context) (string, error), authorize func(context.Context, string, string) (func(context.Context) error, internal.Session, error)) module.Module {
	var anchors *internalflows.AnchorStore
	if s != nil && s.Anchors() != nil {
		anchors = s.Anchors()
	} else {
		anchors = internalflows.NewAnchorStore()
	}
	h := &handler{service: s, anchors: anchors, resolveGatewayCreditCaller: resolve, authorizeAgentRun: authorize}
	return module.Module{Name: "device-control", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/devices", h.listDevices).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/discover", h.discoverDevices).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/relations", h.deviceRelations).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/relations/confirm", h.confirmRelation).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/diagnostics", h.deviceDiagnostics).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}", h.describeDevice).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}", h.forgetDevice).Methods(http.MethodDelete)
		r.HandleFunc("/api/v1/devices/{id}/state", h.deviceState).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/observations", h.deviceObservations).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/surface", h.deviceSurfaceHandler).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/routes", h.deviceRoutes).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/applications", h.deviceApplications).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/plan", h.devicePlan).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/run", h.runGoal).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/stream", h.deviceObservationStream).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/controller/hold", h.holdControllerState).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/controller/clear", h.clearControllerState).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/tv-hardware", h.tvHardware).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/performance", h.devicePerformance).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/tv-input/select", h.selectTVInput).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/semantics", h.deviceSemantics).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/pair/start", h.startPairDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/pair/complete", h.finishPairDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/pair/cancel", h.finishPairDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/actuate", h.actuateDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/screen", h.screenDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/capture", h.captureDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/frames", h.deviceFrames).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/media-sessions", h.routedMediaOpen).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/media-sessions/{session}/pull", h.routedMediaPull).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/media-sessions/{session}/close", h.routedMediaClose).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/routed-guests", h.routedGuestOpen).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/routed-guests/{id}/close", h.routedGuestClose).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/routed-guests/{id}/status", h.routedGuestStatus).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/launch", h.launchApp).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/install", h.installApp).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/apps", h.appLifecycle).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/applications/{package}/data", h.deviceAppData).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/applications/{package}/data/file", h.deviceAppDataFile).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/applications/{package}/data/export", h.deviceAppDataExport).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/applications/{package}/data/query", h.deviceAppDataQuery).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/applications/{package}/data/write", h.deviceAppDataWrite).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/applications/{package}/data/write/stream", h.deviceAppDataWriteStream).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/volume", h.volumeDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/merge", h.mergeDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/split", h.splitDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/events", h.deviceEvents).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/devices/{id}/webview/attach", h.attachWebView).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/webview/detach", h.detachWebView).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/webview/recoveries", h.listWebViewAttachmentRecoveries).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/webview/recoveries/forget", h.forgetWebViewOwnershipConflict).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/auth/profiles", h.listAuthProfiles).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/auth/profiles", h.createAuthProfile).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/auth/profiles/{id}", h.getAuthProfile).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/auth/profiles/{id}", h.updateAuthProfile).Methods(http.MethodPut)
		r.HandleFunc("/api/v1/auth/profiles/{id}", h.revokeAuthProfile).Methods(http.MethodDelete)
		r.HandleFunc("/api/v1/auth/profiles/{id}/provision", h.provisionAuthCredential).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/auth/profiles/{id}/credential", h.deleteAuthCredential).Methods(http.MethodDelete)
		r.HandleFunc("/api/v1/auth/profiles/{id}/test", h.testAuthProfile).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/auth/unlock", h.unlockDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/promote", h.promoteDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/{id}/reconnect", h.reconnectDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/conformance/android", h.androidConformancePlan).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/conformance/android/run", h.runAndroidConformance).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/connect", h.connectDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/onboard-network", h.onboardNetworkDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/devices/pair-wireless", h.pairWirelessDevice).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/strategies", h.listStrategies).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/strategies/{id}/verify", h.verifyStrategy).Methods(http.MethodGet, http.MethodPost)
		r.HandleFunc("/api/v1/operations", h.listOperations).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/skills", h.listSkills).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/skills/{id}", h.getSkill).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/observations", h.listObservations).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/components", h.listComponents).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/components/{name}/actions/{action}", h.runComponentAction).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/app-storage/catalog", h.appStorageCatalog).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/actions", h.listActions).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/fleet/dispatch", h.dispatchFleetJob).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/fleet/nodes", h.listFleetNodes).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/fleet/devices", h.listFleetDevices).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/fleet/device-state", h.remoteDeviceState).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/fleet/artifact", h.fleetArtifact).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/substrates", h.substratesReport).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/substrates/doctor", h.substratesDoctor).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/substrates/guest", h.substratesGuest).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/sessions", h.listSessions).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/sessions/acquire", h.acquire).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/sessions/{id}/kill", h.kill).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/sessions/{id}/release", h.release).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/sessions/{id}/validate", h.validateLease).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/recordings/start", h.startExternalRecording).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/recordings/inspect", h.inspectExternalRecording).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/recordings/stop", h.stopExternalRecording).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/recordings/concat", h.concatRecordings).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/flows/validate", h.validateFlow).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/flows/run", h.runFlow).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/flows/runs", h.liveFlowRuns).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/flows/runs/{id}/cache", h.forgetLiveFlowRun).Methods(http.MethodDelete)
		r.HandleFunc("/api/v1/flows/retained", h.retainedFlowRuns).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/flows/{id}/export", h.exportFlow).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/flows/{id}/retained", h.retainedFlowRun).Methods(http.MethodGet, http.MethodPost, http.MethodDelete)
		r.HandleFunc("/api/v1/evidence/audit", h.audit).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/evidence/{id}", h.artifact).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/anchors", h.listAnchors).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/anchors", h.createAnchor).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/anchors/{id}", h.deleteAnchor).Methods(http.MethodDelete)
		r.HandleFunc("/api/v1/agents", h.listAgents).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/agents/start", h.startAgent).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agents/{id}/abort", h.abortAgent).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agents/{id}/promote", h.promoteAgent).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions", h.listAgentSessions).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/agent-sessions", h.createAgentSession).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}", h.getAgentSession).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/agent-sessions/{id}/observe", h.observeAgentSession).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/act", h.actAgentSession).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/run", h.runAgentSession).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/pause", h.controlAgentSession("pause")).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/resume", h.controlAgentSession("resume")).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/cancel", h.controlAgentSession("cancel")).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/take-over", h.controlAgentSession("take_over")).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/release", h.controlAgentSession("release")).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/steer", h.steerAgentSession).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/configure", h.configureAgentSession).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/runtime", h.switchAgentSessionRuntime).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/plan", h.planAgentSession).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/agent-sessions/{id}/follow", h.followAgentSession).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/agent-sessions/{id}/events", h.agentSessionEvents).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/agent-sessions/{id}/skills", h.agentSessionSkills).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/agent-sessions/{id}/skill", h.runAgentSessionSkill).Methods(http.MethodPost)
		registerConnectServices(r, h)
	}, Endpoints: Endpoints}
}

type handler struct {
	service                    *internal.Service
	anchors                    *internalflows.AnchorStore
	resolveGatewayCreditCaller func(context.Context) (string, error)
	authorizeAgentRun          func(context.Context, string, string) (func(context.Context) error, internal.Session, error)
	storageMu                  sync.Mutex
	storagePath                string
	storageResolver            appstorage.Resolver
	storageLoaded              bool
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	write(w, status, map[string]any{"status": "failed", "code": code, "message": message})
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "flow_runs_live", Path: "/api/v1/flows/runs", Method: "GET", Summary: "List process-local completed run IDs and active flow count", Category: "flows", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "flow_run_cache_forget", Path: "/api/v1/flows/runs/{id}/cache", Method: "DELETE", Summary: "Forget one completed process-local run cache entry", Category: "flows", RESTException: module.ThirdPartyJSONREST("DELETE")},
	{ID: "flow_runs_retained", Path: "/api/v1/flows/retained", Method: "GET", Summary: "List explicitly retained run IDs", Category: "flows", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "flow_run_retain", Path: "/api/v1/flows/{id}/retained", Method: "POST", Summary: "Explicitly retain a completed run and flow", Category: "flows", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "flow_run_retained_get", Path: "/api/v1/flows/{id}/retained", Method: "GET", Summary: "Read a retained run and flow", Category: "flows", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "flow_run_retained_delete", Path: "/api/v1/flows/{id}/retained", Method: "DELETE", Summary: "Delete a retained run record", Category: "flows", RESTException: module.ThirdPartyJSONREST("DELETE")},
	{ID: "devices_list", Path: "/api/v1/devices", Method: "GET", Summary: "List devices and probed capabilities", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_discover", Path: "/api/v1/devices/discover", Method: "POST", Summary: "Search selected device transports or browse nearby TV and Cast services", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_semantics", Path: "/api/v1/devices/{id}/semantics", Method: "POST", Summary: "Read a bounded accessibility snapshot under a device lease", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_state", Path: "/api/v1/devices/{id}/state", Method: "GET", Summary: "Read live device state", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_observations", Path: "/api/v1/devices/{id}/observations", Method: "GET", Summary: "Project the observation catalog against a device's per-transport declarations", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_surface", Path: "/api/v1/devices/{id}/surface", Method: "GET", Summary: "One device's executable steps, observation modalities, route plans and gaps, plus optional live state", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_routes", Path: "/api/v1/devices/{id}/routes", Method: "GET", Summary: "Server-owned ordered transport route plans for one device, with reasons for every unavailable candidate", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_applications", Path: "/api/v1/devices/{id}/applications", Method: "GET", Summary: "Installed applications with declared storage locations and the current foreground package", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_app_data", Path: "/api/v1/devices/{id}/applications/{package}/data", Method: "GET", Summary: "List bounded metadata below one installed application's declared data directory through the platform authority", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_app_data_file", Path: "/api/v1/devices/{id}/applications/{package}/data/file", Method: "GET", Summary: "Read bounded bytes of one regular file below an installed application's declared data directory", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_app_data_export", Path: "/api/v1/devices/{id}/applications/{package}/data/export", Method: "GET", Summary: "Read one resumable bounded chunk (with offset progress, EOF and SHA-256) of a regular file below an installed application's declared data directory", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_app_data_query", Path: "/api/v1/devices/{id}/applications/{package}/data/query", Method: "POST", Summary: "Run one bounded read-only SQL query against a SQLite database below an installed application's declared data directory", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_app_data_write", Path: "/api/v1/devices/{id}/applications/{package}/data/write", Method: "POST", Summary: "Apply one confirmed, lease-owned SQLite write or bounded atomic migration transactionally on an Android device with a pre-write backup below the declared data directory", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_app_data_write_stream", Path: "/api/v1/devices/{id}/applications/{package}/data/write/stream", Method: "POST", Summary: "Run one confirmed, lease-owned SQLite write while streaming bounded stage and per-chunk progress events and the final result or error over SSE", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_plan", Path: "/api/v1/devices/{id}/plan", Method: "GET", Summary: "Resolve a goal to a deterministic route, or the observation it needs, before any inference", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_run", Path: "/api/v1/devices/{id}/run", Method: "POST", Summary: "Execute a goal's cheapest deterministic route in one call, or report the observation it needs; never spends inference", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_observation_stream", Path: "/api/v1/devices/{id}/stream", Method: "GET", Summary: "Follow selected observation modalities live over SSE, with honest gap events", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_pair_start", Path: "/api/v1/devices/{id}/pair/start", Method: "POST", Summary: "Start the owner-present Android TV Remote pairing handshake", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_pair_complete", Path: "/api/v1/devices/{id}/pair/complete", Method: "POST", Summary: "Complete an owner-present Android TV Remote pairing handshake", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_pair_cancel", Path: "/api/v1/devices/{id}/pair/cancel", Method: "POST", Summary: "Dismiss the active Android TV Remote pairing prompt", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_actuate", Path: "/api/v1/devices/{id}/actuate", Method: "POST", Summary: "Send one lease-owned direct device command", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_controller_hold", Path: "/api/v1/devices/{id}/controller/hold", Method: "POST", Summary: "Hold a complete button/axis state for a bounded interval under an exclusive lease, then release to neutral", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_controller_clear", Path: "/api/v1/devices/{id}/controller/clear", Method: "POST", Summary: "Release all stateful controller buttons and axes under the current exclusive lease", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_screen", Path: "/api/v1/devices/{id}/screen", Method: "POST", Summary: "Wake, sleep or prepare a device with verified state", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_capture", Path: "/api/v1/devices/{id}/capture", Method: "POST", Summary: "Capture a still or bounded recording through the flow owner", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_frames", Path: "/api/v1/devices/{id}/frames", Method: "POST", Summary: "Capture a bounded batch of workspace frames under a locally held or Bridge-confirmed lease", Category: "devices", RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "The viewer decodes the bounded frame bundle bytes directly."}},
	{ID: "devices_media_open", Path: "/api/v1/devices/{id}/media-sessions", Method: "POST", Summary: "Open a persistent node-side live-media session under a locally held or Bridge-confirmed observation lease", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_media_pull", Path: "/api/v1/devices/{id}/media-sessions/{session}/pull", Method: "POST", Summary: "Pull the next bounded frame or H.264 picture batch from a persistent live-media session", Category: "devices", RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "The viewer decodes the bounded media bundle bytes directly."}},
	{ID: "devices_media_close", Path: "/api/v1/devices/{id}/media-sessions/{session}/close", Method: "POST", Summary: "Close a persistent live-media session and release its node-local observation session", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "routed_guests_open", Path: "/api/v1/routed-guests", Method: "POST", Summary: "Open a persistent node-side isolated Android guest under a Bridge-confirmed reach", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "routed_guests_close", Path: "/api/v1/routed-guests/{id}/close", Method: "POST", Summary: "Close a persistent node-side isolated Android guest and remove its local target", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "routed_guests_status", Path: "/api/v1/routed-guests/{id}/status", Method: "POST", Summary: "Report whether a routed Android guest is still alive without refreshing its idle deadline", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_tv_hardware", Path: "/api/v1/devices/{id}/tv-hardware", Method: "GET", Summary: "Read source-attributed Android TV input, CEC, firmware and capture-path facts", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_tv_input_select", Path: "/api/v1/devices/{id}/tv-input/select", Method: "POST", Summary: "Select one freshly enumerated TV input under a lease and verify current-input readback", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_install", Path: "/api/v1/devices/{id}/install", Method: "POST", Summary: "Install a local APK, verify it, and optionally open and screenshot it", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_launch", Path: "/api/v1/devices/{id}/launch", Method: "POST", Summary: "Open an app by name or package and verify it reached the foreground", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_relations_confirm", Path: "/api/v1/devices/relations/confirm", Method: "POST", Summary: "Confirm a same-host transport candidate as one physical device", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_app_lifecycle", Path: "/api/v1/devices/{id}/apps", Method: "POST", Summary: "Run one confirmed, lease-owned app lifecycle operation", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_merge", Path: "/api/v1/devices/{id}/merge", Method: "POST", Summary: "Merge identities under an owner-asserted claim", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_split", Path: "/api/v1/devices/{id}/split", Method: "POST", Summary: "Split a previously merged identity", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_events", Path: "/api/v1/devices/{id}/events", Method: "GET", Summary: "Stream device state changes over SSE", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "webview_attach", Path: "/api/v1/devices/{id}/webview/attach", Method: "POST", Summary: "Attach to an application WebView under a device lease", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "webview_detach", Path: "/api/v1/devices/{id}/webview/detach", Method: "POST", Summary: "Release a local forward created by an owned WebView attachment", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "webview_recoveries", Path: "/api/v1/devices/{id}/webview/recoveries", Method: "POST", Summary: "List attachment cleanup handles using the original active lease token", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "webview_recoveries_forget", Path: "/api/v1/devices/{id}/webview/recoveries/forget", Method: "POST", Summary: "Forget an ownership-conflict journal without touching its forward", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "auth_profiles_list", Path: "/api/v1/auth/profiles", Method: "GET", Summary: "List authentication profiles", Category: "auth", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "auth_profile_create", Path: "/api/v1/auth/profiles", Method: "POST", Summary: "Create a reference-only authentication profile", Category: "auth", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "auth_profile_get", Path: "/api/v1/auth/profiles/{id}", Method: "GET", Summary: "Inspect an authentication profile", Category: "auth", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "auth_profile_update", Path: "/api/v1/auth/profiles/{id}", Method: "PUT", Summary: "Update authentication profile metadata", Category: "auth", RESTException: module.ThirdPartyJSONREST("PUT")},
	{ID: "auth_profile_revoke", Path: "/api/v1/auth/profiles/{id}", Method: "DELETE", Summary: "Revoke an authentication profile", Category: "auth", RESTException: module.ThirdPartyJSONREST("DELETE")},
	{ID: "auth_profile_provision", Path: "/api/v1/auth/profiles/{id}/provision", Method: "POST", Summary: "Provision a credential from stdin", Category: "auth", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "auth_profile_delete_credential", Path: "/api/v1/auth/profiles/{id}/credential", Method: "DELETE", Summary: "Delete an authority-held credential", Category: "auth", RESTException: module.ThirdPartyJSONREST("DELETE")},
	{ID: "auth_profile_test", Path: "/api/v1/auth/profiles/{id}/test", Method: "POST", Summary: "Check authentication provider readiness", Category: "auth", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "auth_unlock", Path: "/api/v1/auth/unlock", Method: "POST", Summary: "Unlock a device and verify the live postcondition", Category: "auth", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "flow_export", Path: "/api/v1/flows/{id}/export", Method: "GET", Summary: "Export a completed run as a replayable flow", Category: "flows", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "devices_forget", Path: "/api/v1/devices/{id}", Method: "DELETE", Summary: "Forget a retained device identity", Category: "devices", RESTException: module.ThirdPartyJSONREST("DELETE")},
	{ID: "devices_connect", Path: "/api/v1/devices/connect", Method: "POST", Summary: "Show guided device onboarding", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_onboard_network", Path: "/api/v1/devices/onboard-network", Method: "POST", Summary: "Onboard a directly-addressable network ADB endpoint", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "devices_pair_wireless", Path: "/api/v1/devices/pair-wireless", Method: "POST", Summary: "Pair an Android phone's Wireless debugging with the six-digit code", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "android_conformance_plan", Path: "/api/v1/conformance/android", Method: "GET", Summary: "Describe the physical Android conformance plan", Category: "conformance", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "android_conformance_run", Path: "/api/v1/conformance/android/run", Method: "POST", Summary: "Run physical Android conformance against a fixture", Category: "conformance", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "operations_list", Path: "/api/v1/operations", Method: "GET", Summary: "List the native step kinds with their requirement and execution rules", Category: "strategies", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "observations_list", Path: "/api/v1/observations", Method: "GET", Summary: "List the observation modalities with their gating capability, acquisition shape and requirement", Category: "strategies", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "components_list", Path: "/api/v1/components", Method: "GET", Summary: "Resolve declared host components for this machine with artifacts, readiness and guided actions", Category: "strategies", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "components_action", Path: "/api/v1/components/{name}/actions/{action}", Method: "POST", Summary: "Run one declared host-component action: verify, install, update or repair", Category: "strategies", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "actions_list", Path: "/api/v1/actions", Method: "GET", Summary: "List shared onboarding and component action specs with owner, inputs, instructions and verification", Category: "strategies", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "app_storage_catalog", Path: "/api/v1/app-storage/catalog", Method: "GET", Summary: "Query the declared known-application storage catalog merged with its live-reloaded operator overlay", Category: "strategies", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "strategies_list", Path: "/api/v1/strategies", Method: "GET", Summary: "List strategy dispositions", Category: "strategies", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "strategy_verify", Path: "/api/v1/strategies/{id}/verify", Method: "GET", Summary: "Run fixed strategy conformance", Category: "strategies", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "fleet_dispatch", Path: "/api/v1/fleet/dispatch", Method: "POST", Summary: "Run a device-control verb on a trusted node", Category: "fleet", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "fleet_nodes", Path: "/api/v1/fleet/nodes", Method: "GET", Summary: "List fleet nodes and their execution substrates", Category: "fleet", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "fleet_devices", Path: "/api/v1/fleet/devices", Method: "GET", Summary: "List each node's device inventory", Category: "fleet", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "fleet_device_state", Path: "/api/v1/fleet/device-state", Method: "POST", Summary: "Read a device's live state from the node that hosts it", Category: "fleet", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "fleet_artifact", Path: "/api/v1/fleet/artifact", Method: "GET", Summary: "Fetch the bytes a dispatched run produced", Category: "fleet", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "substrates_report", Path: "/api/v1/substrates", Method: "GET", Summary: "Report the execution-substrate catalogue, host probe, machine profile and linked providers", Category: "substrates", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "substrates_doctor", Path: "/api/v1/substrates/doctor", Method: "GET", Summary: "Per-substrate readiness with a named remedy for every gap", Category: "substrates", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "substrates_guest", Path: "/api/v1/substrates/guest", Method: "GET", Summary: "Where a hardware-accelerated guest could run: a local, remote or explicit gap", Category: "substrates", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "sessions_list", Path: "/api/v1/sessions", Method: "GET", Summary: "List live leases", Category: "sessions", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "sessions_acquire", Path: "/api/v1/sessions/acquire", Method: "POST", Summary: "Acquire an exclusive lease", Category: "sessions", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "session_kill", Path: "/api/v1/sessions/{id}/kill", Method: "POST", Summary: "Immediately kill a session", Category: "sessions", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "session_release", Path: "/api/v1/sessions/{id}/release", Method: "POST", Summary: "Release a lease", Category: "sessions", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "flow_validate", Path: "/api/v1/flows/validate", Method: "POST", Summary: "Preflight a flow against a strategy", Category: "flows", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "flow_run", Path: "/api/v1/flows/run", Method: "POST", Summary: "Run a bounded flow", Category: "flows", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "audit_list", Path: "/api/v1/evidence/audit", Method: "GET", Summary: "List device verb audit records", Category: "evidence", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "artifact_get", Path: "/api/v1/evidence/{id}", Method: "GET", Summary: "Read a retained evidence artifact", Category: "evidence", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "anchors_list", Path: "/api/v1/anchors", Method: "GET", Summary: "List saved visual anchors", Category: "flows", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "anchors_create", Path: "/api/v1/anchors", Method: "POST", Summary: "Create a normalized visual anchor", Category: "flows", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "anchors_delete", Path: "/api/v1/anchors/{id}", Method: "DELETE", Summary: "Delete a visual anchor", Category: "flows", RESTException: module.ThirdPartyJSONREST("DELETE")},
	{ID: "agents_list", Path: "/api/v1/agents", Method: "GET", Summary: "List deterministic agent runs", Category: "agents", RESTException: &module.RESTException{
		Reason: module.RESTReasonThirdPartyShape,
		Note:   "Agent-run inventory is a scenario-owned JSON projection until the agent-run proto is published.",
		ProtoPayloads: &module.RESTProtoPayloads{
			Request:  module.RESTPayload{Transport: "none", Conformance: "none"},
			Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
		},
	}},
	{ID: "agents_start", Path: "/api/v1/agents/start", Method: "POST", Summary: "Start a skill-gated agent run", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_abort", Path: "/api/v1/agents/{id}/abort", Method: "POST", Summary: "Abort an agent run", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_promote", Path: "/api/v1/agents/{id}/promote", Method: "POST", Summary: "Promote a passing agent run", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_sessions_list", Path: "/api/v1/agent-sessions", Method: "GET", Summary: "List persistent interactive agent sessions owned by the operator", Category: "agents", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "agent_session_create", Path: "/api/v1/agent-sessions", Method: "POST", Summary: "Create a persistent interactive agent session with goal, context and selected live observation modalities", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_get", Path: "/api/v1/agent-sessions/{id}", Method: "GET", Summary: "Read one interactive agent session with steering, actions, observations and events", Category: "agents", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "agent_session_observe", Path: "/api/v1/agent-sessions/{id}/observe", Method: "POST", Summary: "Read compact observations for the session's selected live modalities, optionally changing the selection", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_act", Path: "/api/v1/agent-sessions/{id}/act", Method: "POST", Summary: "Execute a bounded batch of coordinate-free actions under one session lease with per-action checkpoints; requires the current expected_revision", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_run", Path: "/api/v1/agent-sessions/{id}/run", Method: "POST", Summary: "Delegate the session goal to a bounded background agent run that consumes steering between iterations and honors pause/takeover", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_pause", Path: "/api/v1/agent-sessions/{id}/pause", Method: "POST", Summary: "Pause a session at the next action boundary while retaining goal, context and history", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_resume", Path: "/api/v1/agent-sessions/{id}/resume", Method: "POST", Summary: "Resume a paused interactive agent session", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_cancel", Path: "/api/v1/agent-sessions/{id}/cancel", Method: "POST", Summary: "Cancel an interactive agent session and interrupt any action in flight", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_take_over", Path: "/api/v1/agent-sessions/{id}/take-over", Method: "POST", Summary: "Yield device control to a person and interrupt any agent action in flight", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_release", Path: "/api/v1/agent-sessions/{id}/release", Method: "POST", Summary: "Return control from a person to the interactive agent session", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_steer", Path: "/api/v1/agent-sessions/{id}/steer", Method: "POST", Summary: "Record a correction or replace the session objective as retained steering context", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_configure", Path: "/api/v1/agent-sessions/{id}/configure", Method: "POST", Summary: "Update a live session's goal, context or selected observation modalities without losing history", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_runtime", Path: "/api/v1/agent-sessions/{id}/runtime", Method: "POST", Summary: "Switch a live session's runtime variant (observation preference and planning mode) while retaining its goal, context, steering and history", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_plan", Path: "/api/v1/agent-sessions/{id}/plan", Method: "POST", Summary: "Plan the next coordinate-free action against the live session world (state, semantics, declared steps and steering) under the persisted runtime profile without dispatching a device action, returning the validated plan and gateway provider/privacy/usage evidence", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "agent_session_follow", Path: "/api/v1/agent-sessions/{id}/follow", Method: "GET", Summary: "Follow the session's selected observation modalities live over SSE, switching sources when the selection changes without reconnecting", Category: "agents", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "agent_session_events", Path: "/api/v1/agent-sessions/{id}/events", Method: "GET", Summary: "Stream one interactive agent session's events with monotonic sequence numbers and replay", Category: "agents", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "skills_list", Path: "/api/v1/skills", Method: "GET", Summary: "List the declared coordinate-free device skill catalog", Category: "agents", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "skills_get", Path: "/api/v1/skills/{id}", Method: "GET", Summary: "Read one declared coordinate-free device skill with parameters and step templates", Category: "agents", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "agent_session_skills", Path: "/api/v1/agent-sessions/{id}/skills", Method: "GET", Summary: "Project the declared skill catalog against a session's selected device surface with applicability and exact gaps", Category: "agents", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "agent_session_skill_run", Path: "/api/v1/agent-sessions/{id}/skill", Method: "POST", Summary: "Resolve and execute one declared coordinate-free device skill as a session turn with typed arguments and revision guard", Category: "agents", RESTException: module.ThirdPartyJSONREST("POST")},
}
