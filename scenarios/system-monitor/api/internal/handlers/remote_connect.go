package handlers

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/operatorsession"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"

	// Register the system-monitor service descriptors used by the dynamic
	// relay. The handlers import these packages for local RPCs too, but the
	// blank imports keep descriptor availability explicit in one place.
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/alerts"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/devicegraph"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/forensics"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/investigations"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/logs"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/reports"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/scripts"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
)

const remoteConnectPrefix = "/vrooli.system_monitor.v1."

// remoteScenarioCaller is the narrow Bridge seam used by the relay; keeping it
// small lets tests verify admission and protocol handling without Bridge.
type remoteScenarioCaller interface {
	CallScenario(context.Context, nodereach.ScenarioRequest) ([]byte, error)
}

// RemoteConnectRelay forwards read-only system-monitor Connect procedures to
// a selected Bridge node. The browser's existing typed contracts are preserved:
// JSON requests are decoded to the generated method descriptor, relayed as
// protobuf through Bridge's governed scenario proxy, and returned as JSON.
type RemoteConnectRelay struct {
	bridge *nodereach.Client
	caller remoteScenarioCaller
	log    logx.Logger
}

// NewRemoteConnectRelay builds the read-only node relay.
func NewRemoteConnectRelay(cfg *config.Config, log logx.Logger) *RemoteConnectRelay {
	if log == nil {
		log = logx.Default()
	}
	client := nodereach.New(nodereach.Config{
		Token:         cfg.Server.BridgeToken,
		TokenProvider: operatorsession.LocalOwnerTokenProvider(),
	})
	return &RemoteConnectRelay{bridge: client, caller: client, log: log}
}

// Wrap intercepts Connect requests carrying a node query and forwards them.
// Local procedures keep their normal handlers and behavior.
func (h *RemoteConnectRelay) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h == nil || r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, remoteConnectPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		nodeID := strings.TrimSpace(r.URL.Query().Get("node"))
		if nodeID == "" {
			next.ServeHTTP(w, r)
			return
		}
		h.handle(w, r, nodeID)
	})
}

func (h *RemoteConnectRelay) handle(w http.ResponseWriter, r *http.Request, nodeID string) {
	serviceName, methodName, method, ok := resolveRemoteMethod(r.URL.Path)
	if !ok {
		httputil.HandleError(w, h.log, r, apierrors.NotFound("remote procedure", r.URL.Path))
		return
	}
	if !remoteReadableProcedure(serviceName, methodName) {
		httputil.HandleError(w, h.log, r, apierrors.Forbidden("remote machine access is read-only"))
		return
	}
	if h.caller == nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
		return
	}
	if !remoteTargetCurrent(r, h.bridge, nodeID) {
		httputil.HandleError(w, h.log, r, apierrors.Conflict(remoteStaleAccessMessage))
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20+1))
	if err != nil || len(body) > 4<<20 {
		httputil.HandleError(w, h.log, r, apierrors.Validation("request", "request body is invalid or exceeds the supported bound"))
		return
	}
	request := dynamicpb.NewMessage(method.Input())
	if len(strings.TrimSpace(string(body))) > 0 {
		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "json") {
			err = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(body, request)
		} else {
			err = proto.Unmarshal(body, request)
		}
		if err != nil {
			httputil.HandleError(w, h.log, r, apierrors.Validation("request", "request payload does not match the remote procedure"))
			return
		}
	}
	wire, err := proto.Marshal(request)
	if err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Internal("could not encode remote request", err))
		return
	}

	callCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	raw, err := h.caller.CallScenario(callCtx, nodereach.ScenarioRequest{
		NodeID: nodeID, Scenario: "system-monitor", Procedure: "/" + serviceName + "/" + methodName,
		Body: wire, Timeout: 9 * time.Second, MaxResponse: 8 << 20,
	})
	if err != nil {
		if h.log != nil {
			h.log.Warn("remote Connect relay failed", "node", nodeID, "procedure", serviceName+"."+methodName, "error", err.Error())
		}
		httputil.HandleError(w, h.log, r, remoteFailure(err))
		return
	}
	if !remoteTargetCurrent(r, h.bridge, nodeID) {
		httputil.HandleError(w, h.log, r, apierrors.Conflict(remoteStaleAccessMessage))
		return
	}
	response := dynamicpb.NewMessage(method.Output())
	if err := proto.Unmarshal(raw, response); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("selected machine returned an invalid response"))
		return
	}
	payload, err := protojson.MarshalOptions{UseProtoNames: false}.Marshal(response)
	if err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Internal("could not encode remote response", err))
		return
	}
	_ = httputil.WriteRaw(w, http.StatusOK, "application/json", payload)
}

func resolveRemoteMethod(path string) (string, string, protoreflect.MethodDescriptor, bool) {
	trimmed := strings.Trim(strings.TrimSpace(path), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", nil, false
	}
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(parts[0]))
	if err != nil {
		return "", "", nil, false
	}
	service, ok := descriptor.(protoreflect.ServiceDescriptor)
	if !ok {
		return "", "", nil, false
	}
	method := service.Methods().ByName(protoreflect.Name(parts[1]))
	if method == nil {
		return "", "", nil, false
	}
	return parts[0], parts[1], method, true
}

func remoteTargetCurrent(r *http.Request, bridge *nodereach.Client, nodeID string) bool {
	query := r.URL.Query()
	if !query.Has("binding") {
		return true
	}
	if bridge == nil {
		return false
	}
	return len(query["binding"]) == 1 && currentTarget(r.Context(), bridge, nodeID, query.Get("binding"))
}

var remoteReadableProcedures = map[string]map[string]bool{
	"vrooli.system_monitor.v1.metrics.MetricsService": {
		"GetCurrentMetrics": true, "GetDetailedMetrics": true, "GetNetworkDiagnostic": true,
		"GetProcessMonitor": true, "GetProcessTimeline": true, "GetInfrastructureMonitor": true,
		"GetMetricsTimeline": true, "GetDiskDetail": true, "GetDiskReadActivity": true,
	},
	"vrooli.system_monitor.v1.devicegraph.DeviceGraphService": {
		"GetDeviceGraph": true,
	},
	"vrooli.system_monitor.v1.alerts.AlertsService": {
		"ListAlerts": true,
	},
	"vrooli.system_monitor.v1.investigations.InvestigationsService": {
		"GetInvestigation": true, "GetLatestInvestigation": true, "ListInvestigations": true,
		"GetCooldownStatus": true, "GetTriggers": true,
	},
	"vrooli.system_monitor.v1.scripts.ScriptsService": {
		"ListScripts": true, "GetScript": true, "ListRuns": true, "GetRun": true,
	},
	"vrooli.system_monitor.v1.reports.ReportsService": {
		"ListReports": true, "GetReport": true,
	},
	"vrooli.system_monitor.v1.capacity.CapacityService": {
		"GetCapacityOverview": true, "ListCapacityClaims": true, "ReconcileCapacity": true,
		"CheckJobFit": true, "GetCapacityUsage": true, "GetCapacityQueue": true,
		"GetCapacityFootprints": true, "GetCapacityConsumers": true, "GetCapacityPolicy": true,
	},
	"vrooli.system_monitor.v1.logs.LogsService": {
		"QueryLogs": true, "ListLogUnits": true, "ListLogBoots": true,
	},
	"vrooli.system_monitor.v1.forensics.ForensicsService": {
		"GetForensicsSummary": true, "GetPstore": true, "GetBootHistory": true, "GetMCE": true,
	},
}

func remoteReadableProcedure(serviceName, methodName string) bool {
	return remoteReadableProcedures[serviceName][methodName]
}
