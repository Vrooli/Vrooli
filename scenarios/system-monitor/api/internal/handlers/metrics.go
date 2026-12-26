package handlers

// DOC: docs/reference/api-endpoints.md#metrics

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/operatorsession"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/convert"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services"
)

// MetricsHandler handles metrics-related requests
type MetricsHandler struct {
	log        logx.Logger
	config     *config.Config
	monitorSvc MonitorQuerier
	bridge     *nodereach.Client
	rentals    *fleetRentalReader
}

// NewMetricsHandler creates a new metrics handler
func NewMetricsHandler(cfg *config.Config, monitorSvc MonitorQuerier, log logx.Logger) *MetricsHandler {
	return &MetricsHandler{
		log:        log,
		config:     cfg,
		monitorSvc: monitorSvc,
		rentals:    newFleetRentalReader(),
		bridge: nodereach.New(nodereach.Config{
			Token:         cfg.Server.BridgeToken,
			TokenProvider: operatorsession.LocalOwnerTokenProvider(),
		}),
	}
}

// GetCurrentMetrics handles the typed Connect-RPC metrics snapshot contract.
func (h *MetricsHandler) GetCurrentMetrics(ctx context.Context, req *connect.Request[metricspb.GetCurrentMetricsRequest]) (*connect.Response[metricspb.GetCurrentMetricsResponse], error) {
	var (
		metrics *models.MetricsResponse
		err     error
	)
	if req.Msg.GetFresh() {
		metrics, err = h.monitorSvc.GetCurrentMetricsFresh(ctx)
	} else {
		metrics, err = h.monitorSvc.GetCurrentMetrics(ctx)
	}
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetCurrentMetricsResponse{
		Metrics: convert.MetricsResponseToProto(metrics),
	}), nil
}

// GetDetailedMetrics handles the typed Connect-RPC detailed metrics contract.
func (h *MetricsHandler) GetDetailedMetrics(ctx context.Context, _ *connect.Request[metricspb.GetDetailedMetricsRequest]) (*connect.Response[metricspb.GetDetailedMetricsResponse], error) {
	metrics, err := h.monitorSvc.GetDetailedMetrics(ctx)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetDetailedMetricsResponse{
		Metrics: convert.DetailedMetricsToProto(metrics),
	}), nil
}

// GetNetworkDiagnostic handles the bounded, on-demand network inventory.
func (h *MetricsHandler) GetNetworkDiagnostic(ctx context.Context, req *connect.Request[metricspb.GetNetworkDiagnosticRequest]) (*connect.Response[metricspb.GetNetworkDiagnosticResponse], error) {
	topN := int(req.Msg.GetTopN())
	if topN <= 0 {
		topN = 10
	}
	maxDuration := time.Duration(req.Msg.GetMaxDurationMs()) * time.Millisecond
	if maxDuration <= 0 {
		maxDuration = 2 * time.Second
	}
	if maxDuration > 10*time.Second {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("max_duration_ms must not exceed 10000"))
	}
	snapshot, err := h.monitorSvc.GetNetworkDiagnostic(ctx, topN, maxDuration, req.Msg.GetIncludeAddresses())
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetNetworkDiagnosticResponse{Snapshot: convert.NetworkDiagnosticSnapshotToProto(snapshot)}), nil
}

// GetProcessMonitor handles the typed Connect-RPC process monitor contract.
func (h *MetricsHandler) GetProcessMonitor(ctx context.Context, _ *connect.Request[metricspb.GetProcessMonitorRequest]) (*connect.Response[metricspb.GetProcessMonitorResponse], error) {
	data, err := h.monitorSvc.GetProcessMonitorData(ctx)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetProcessMonitorResponse{
		Data: convert.ProcessMonitorDataToProto(data),
	}), nil
}

// GetProcessTimeline handles the typed Connect-RPC process attribution timeline contract.
func (h *MetricsHandler) GetProcessTimeline(ctx context.Context, req *connect.Request[metricspb.GetProcessTimelineRequest]) (*connect.Response[metricspb.GetProcessTimelineResponse], error) {
	window := 5 * time.Minute
	if req.Msg.GetWindowSeconds() > 0 {
		window = time.Duration(req.Msg.GetWindowSeconds()) * time.Second
	}
	top := 20
	if req.Msg.GetTop() > 0 {
		top = int(req.Msg.GetTop())
	}
	owner := req.Msg.GetOwner()
	rank := req.Msg.GetRank()
	if rank == "" {
		rank = "cpu"
	}

	var entries []repository.ProcessTimelineEntry
	var err error
	from, to := req.Msg.StartUtc, req.Msg.EndUtc
	if from != nil || to != nil {
		if !from.IsValid() || !to.IsValid() || req.Msg.WindowSeconds != nil || !validProcessRange(from.AsTime(), to.AsTime()) {
			return nil, connectError(apierrors.Validation("start_utc/end_utc", "provide a positive range up to 24 hours and omit window_seconds"))
		}
		start, end := from.AsTime(), to.AsTime()
		window = end.Sub(start)
		entries, err = h.monitorSvc.GetProcessTimelineInRange(ctx, start, end, owner, top, rank)
	} else {
		entries, err = h.monitorSvc.GetProcessTimelineRanked(ctx, window, owner, top, rank)
	}
	if err != nil {
		return nil, connectError(err)
	}
	timeline := convert.ProcessTimelineResponseToProto(int(window.Seconds()), owner, top, rank, entries)
	timeline.StartUtc, timeline.EndUtc = from, to
	return connect.NewResponse(&metricspb.GetProcessTimelineResponse{Timeline: timeline}), nil
}

func validProcessRange(start, end time.Time) bool {
	return !start.IsZero() && end.After(start) && end.Sub(start) <= 24*time.Hour
}

// GetInfrastructureMonitor handles the typed Connect-RPC infrastructure metrics contract.
func (h *MetricsHandler) GetInfrastructureMonitor(ctx context.Context, _ *connect.Request[metricspb.GetInfrastructureMonitorRequest]) (*connect.Response[metricspb.GetInfrastructureMonitorResponse], error) {
	data, err := h.monitorSvc.GetInfrastructureMonitorData(ctx)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetInfrastructureMonitorResponse{
		Data: convert.InfrastructureMonitorDataToProto(data),
	}), nil
}

// GetMetricsTimeline handles the typed Connect-RPC metrics timeline contract.
func (h *MetricsHandler) GetMetricsTimeline(ctx context.Context, req *connect.Request[metricspb.GetMetricsTimelineRequest]) (*connect.Response[metricspb.GetMetricsTimelineResponse], error) {
	windowSeconds := 120
	if req.Msg.GetWindowSeconds() > 0 {
		windowSeconds = int(req.Msg.GetWindowSeconds())
	}
	// Zero asks the service to choose a resolution that covers this window
	// within its bounded sample budget.
	sampleInterval := 0
	if req.Msg.GetSampleIntervalSeconds() > 0 {
		sampleInterval = int(req.Msg.GetSampleIntervalSeconds())
	}

	view := models.TimelineFull
	switch {
	case req.Msg.GetFleetSummary():
		view = models.TimelineFleet
	case req.Msg.GetChartSummary() && req.Msg.GetIncludeInterfaceRates():
		view = models.TimelineNetwork
	case req.Msg.GetChartSummary():
		view = models.TimelineChart
	}
	timeline, err := h.monitorSvc.GetMetricsTimelineView(ctx, windowSeconds, sampleInterval, view)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetMetricsTimelineResponse{
		Timeline: convert.TimelineView(timeline, view),
	}), nil
}

// GetDiskDetail handles the typed Connect-RPC disk detail contract.
func (h *MetricsHandler) GetDiskDetail(ctx context.Context, req *connect.Request[metricspb.GetDiskDetailRequest]) (*connect.Response[metricspb.GetDiskDetailResponse], error) {
	detail, err := h.monitorSvc.GetDiskDetail(ctx, models.DiskDetailRequest{
		Mount:        req.Msg.GetMount(),
		Depth:        int(req.Msg.GetDepth()),
		Limit:        int(req.Msg.GetLimit()),
		IncludeFiles: req.Msg.GetIncludeFiles(),
		VolumesOnly:  req.Msg.GetVolumesOnly(),
	})
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&metricspb.GetDiskDetailResponse{
		Data: convert.DiskDetailResponseToProto(detail),
	}), nil
}

// HandleGetDiskDetail handles GET /api/v1/metrics/disk/details. Local reads
// use the same service path as the Connect verb; node reads relay the typed
// request through Bridge so remote disk detail pages are not forced local-only.
func (h *MetricsHandler) HandleGetDiskDetail(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	request := models.DiskDetailRequest{
		Mount:        strings.TrimSpace(query.Get("mount")),
		IncludeFiles: query.Get("include_files") == "true" || query.Get("include_files") == "1",
		VolumesOnly:  query.Get("volumes_only") == "true" || query.Get("volumes_only") == "1",
	}
	if raw := strings.TrimSpace(query.Get("depth")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			request.Depth = parsed
		}
	}
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			request.Limit = parsed
		}
	}
	if nodeID := strings.TrimSpace(query.Get("node")); nodeID != "" {
		h.handleRemoteDiskDetail(w, r, nodeID, request)
		return
	}
	detail, err := h.monitorSvc.GetDiskDetail(r.Context(), request)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	httputil.SafeProtoJSON(w, h.log, r, convert.DiskDetailResponseToProto(detail))
}

func (h *MetricsHandler) handleRemoteDiskDetail(w http.ResponseWriter, r *http.Request, nodeID string, detailRequest models.DiskDetailRequest) {
	if h.bridge == nil {
		http.Error(w, "Bridge client is unavailable", http.StatusServiceUnavailable)
		return
	}
	callCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	baseURL, err := h.bridge.ScenarioURL(callCtx, nodeID, "system-monitor")
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	client := metricsconnect.NewMetricsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	req := &metricspb.GetDiskDetailRequest{
		Mount:        detailRequest.Mount,
		IncludeFiles: detailRequest.IncludeFiles,
		VolumesOnly:  detailRequest.VolumesOnly,
	}
	if detailRequest.Depth > 0 {
		req.Depth = int32(detailRequest.Depth)
	}
	if detailRequest.Limit > 0 {
		req.Limit = int32(detailRequest.Limit)
	}
	resp, err := client.GetDiskDetail(callCtx, connect.NewRequest(req))
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetData() == nil {
		h.handleNodeClientError(w, r, errors.New("remote disk detail response was empty"))
		return
	}
	httputil.SafeProtoJSON(w, h.log, r, resp.Msg.GetData())
}

// HandleGetDiskReadActivity runs a bounded, explicit host-wide process I/O
// observation for the Disk detail's hot-writer inspection.
func (h *MetricsHandler) HandleGetDiskReadActivity(w http.ResponseWriter, r *http.Request) {
	if nodeID := diskReadActivityNodeID(r); nodeID != "" {
		h.handleRemoteDiskReadActivity(w, r, nodeID)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	activity, err := h.monitorSvc.GetDiskReadActivity(ctx)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	if err := httputil.JSON(w, activity); err != nil {
		h.log.Error("failed to encode process read activity", "error", err, "path", r.URL.Path)
	}
}

// HandleGetCurrentMetrics handles GET /api/v1/metrics/current.
func (h *MetricsHandler) HandleGetCurrentMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteCurrentMetrics(w, r, nodeID)
		return
	}

	fresh := r.URL.Query().Get("fresh")
	var (
		metrics *models.MetricsResponse
		err     error
	)
	if fresh == "1" || fresh == "true" {
		metrics, err = h.monitorSvc.GetCurrentMetricsFresh(ctx)
	} else {
		metrics, err = h.monitorSvc.GetCurrentMetrics(ctx)
	}
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}

	httputil.SafeProtoJSON(w, h.log, r, convert.MetricsResponseToProto(metrics))
}

// HandleGetMachines exposes the same provider-neutral readiness facts used by
// other target surfaces. The local machine is implicit; Bridge nodes are
// listed from the durable registry with freshness already computed by Bridge.
func (h *MetricsHandler) HandleGetMachines(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	// The local host is authoritative even without a Bridge installation.
	// Distinguish incomplete discovery from a verified empty remote registry.
	local := machineView{ID: "", Name: "This machine", OS: runtimeOS(), Arch: runtimeArch(), Online: true, HeartbeatFresh: true, Dispatchable: true, Status: "local", ReadAccess: true}
	local.RemoteUnavailable = h.bridge == nil
	var nodes []*registryv1.Node
	if h.bridge != nil {
		listed, machines, err, lineageUnavailable := h.fetchBridgeInventory(r.Context())
		if err != nil {
			local.RemoteUnavailable = true
		} else {
			local, nodes = reconcileMachineNodes(local, listed, machines, lineageUnavailable)
		}
	}
	if local.RemoteUnavailable {
		_ = httputil.JSON(w, []machineView{local})
		return
	}
	var rentals map[string]*fleetRental
	fleet := r.URL.Query().Get("view") == "fleet"
	rentalsKnown := false
	if fleet && len(nodes) > 0 && h.rentals != nil {
		rentals, rentalsKnown = h.rentals.readTerms(r, nodes)
	}
	result := make([]machineView, 1, len(nodes)+1)
	result[0] = local
	for _, node := range nodes {
		if node == nil {
			continue
		}
		level, summary := grantSummary(node.GetScopes())
		binding := comparisonBinding(node)
		term, unavailable := rentalView(rentals, node.Id, binding, fleet && rentalsKnown)
		result = append(result, machineView{
			Rental: term, RentalUnavailable: unavailable, ID: node.GetId(), Name: firstNonEmpty(node.GetName(), node.GetId()), OS: node.GetOs(), Arch: node.GetArch(),
			Online: node.GetOnline(), HeartbeatFresh: node.GetHeartbeatFresh(), HeartbeatAgeSeconds: heartbeatAge(node),
			Dispatchable: node.GetDispatchable(), Status: node.GetStatus().String(), ComparisonBinding: binding, ReadAccess: hasMachineScope(node.GetScopes(), "read"),
			GrantLevel: level, Grant: summary, Scopes: append([]string(nil), node.GetScopes()...), Readiness: nodeReadiness(node),
		})
	}
	_ = httputil.JSON(w, result)
}

type machineView struct {
	RemoteUnavailable bool               `json:"remote_unavailable,omitempty"`
	RentalUnavailable bool               `json:"rental_unavailable,omitempty"`
	Rental            *fleetRental       `json:"rental,omitempty"`
	Bridge            *machineBridgeView `json:"bridge,omitempty"`
	ReadAccess        bool               `json:"read_access"`
	GrantLevel        string             `json:"grant_level,omitempty"`
	ComparisonBinding string             `json:"comparison_binding,omitempty"`
	ID                string             `json:"id"`
	Name              string             `json:"name"`
	OS                string             `json:"os,omitempty"`
	Arch              string             `json:"arch,omitempty"`
	Online            bool               `json:"online"`
	HeartbeatFresh    bool               `json:"heartbeat_fresh"`
	// A pointer, not an int with omitempty: a heartbeat that arrived this
	// second has age 0, and `omitempty` would drop that as if the node had
	// never reported — which reads on the UI as "no age known" for the
	// freshest node in the fleet.
	HeartbeatAgeSeconds *int64           `json:"heartbeat_age_seconds,omitempty"`
	Dispatchable        bool             `json:"dispatchable"`
	Status              string           `json:"status"`
	Grant               string           `json:"grant,omitempty"`
	Scopes              []string         `json:"scopes,omitempty"`
	Readiness           []map[string]any `json:"readiness,omitempty"`
}

// heartbeatAge reports the node's heartbeat age when the registry has one.
// Nodes that never reported return nil so a surface can say "unknown" instead
// of presenting a fabricated zero.
func heartbeatAge(node *registryv1.Node) *int64 {
	if !node.GetRegistryRecordPresent() {
		return nil
	}
	age := node.GetHeartbeatAgeSeconds()
	return &age
}

// grantSummary is the operator-facing form of a node's concrete scopes. Keep
// the raw scopes beside it for audit, but make the common permission level
// legible in product controls without requiring an operator to parse scope
// syntax.
func grantSummary(scopes []string) (string, string) {
	hasRead := hasMachineScope(scopes, "read")
	hasWrite := hasMachineScope(scopes, "write")
	hasDestructive := hasMachineScope(scopes, "destructive")
	switch {
	case hasDestructive && hasWrite && hasRead:
		return "full", "Full control, including destructive actions"
	case hasWrite && hasRead:
		return "operate", "Read and operate; destructive actions withheld"
	case hasRead:
		return "read", "Read only; changes are not permitted"
	default:
		return "none", "No remote actions granted"
	}
}

func nodeReadiness(node *registryv1.Node) []map[string]any {
	return []map[string]any{
		{"identity": "registry_record", "passed": node.GetRegistryRecordPresent()},
		{"identity": "heartbeat_fresh", "passed": node.GetHeartbeatFresh()},
		{"identity": "channel_held", "passed": node.GetChannelHeld()},
		{"identity": "protocol_compatible", "passed": node.GetProtocolCompatible()},
		{"identity": "dispatchable", "passed": node.GetDispatchable()},
	}
}

func (h *MetricsHandler) handleRemoteCurrentMetrics(w http.ResponseWriter, r *http.Request, nodeID string) {
	if h.bridge == nil {
		http.Error(w, "Bridge client is unavailable", http.StatusServiceUnavailable)
		return
	}
	fresh := r.URL.Query().Get("fresh") == "1" || r.URL.Query().Get("fresh") == "true"
	callCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	baseURL, err := h.bridge.ScenarioURL(callCtx, nodeID, "system-monitor")
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	client := metricsconnect.NewMetricsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	resp, err := client.GetCurrentMetrics(callCtx, connect.NewRequest(&metricspb.GetCurrentMetricsRequest{Fresh: fresh}))
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetMetrics() == nil {
		h.handleNodeClientError(w, r, errors.New("remote metrics response was empty"))
		return
	}
	httputil.SafeProtoJSONCamel(w, h.log, r, resp.Msg.GetMetrics())
}

func (h *MetricsHandler) handleNodeClientError(w http.ResponseWriter, r *http.Request, err error) {
	httputil.HandleError(w, h.log, r, remoteFailure(err))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func runtimeOS() string   { return runtime.GOOS }
func runtimeArch() string { return runtime.GOARCH }

// HandleGetPressureSnapshot handles GET /api/v1/metrics/pressure. It is a
// plain JSON operational surface because pressure is host evidence, not part
// of the existing compatibility metrics protobuf.
func (h *MetricsHandler) HandleGetPressureSnapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := h.monitorSvc.GetPressureSnapshot(r.Context())
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	httputil.JSON(w, snapshot) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// HandleGetGPUHistory handles GET /api/v1/forensics/gpu?window=1h. It exposes
// bounded persisted GPU utilization and VRAM evidence without a new scan.
func (h *MetricsHandler) HandleGetGPUHistory(w http.ResponseWriter, r *http.Request) {
	window := time.Hour
	if raw := r.URL.Query().Get("window"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			httputil.HandleError(w, h.log, r, apierrors.Validation("window", "must be a positive duration"))
			return
		}
		window = parsed
	}
	history, err := h.monitorSvc.GetGPUHistory(r.Context(), window)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	httputil.JSON(w, history) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// HandleGetPressureHistory handles GET /api/v1/forensics/pressure?window=1h.
func (h *MetricsHandler) HandleGetPressureHistory(w http.ResponseWriter, r *http.Request) {
	window := time.Hour
	if raw := r.URL.Query().Get("window"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			httputil.HandleError(w, h.log, r, apierrors.Validation("window", "must be a positive duration"))
			return
		}
		window = parsed
	}
	history, err := h.monitorSvc.GetPressureHistory(r.Context(), window)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	httputil.JSON(w, history) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// HandleGetMetricsTimeline handles GET /api/v1/metrics/timeline.
func (h *MetricsHandler) HandleGetMetricsTimeline(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteMetricsTimeline(w, r, nodeID)
		return
	}

	windowSeconds := 120
	if ws := r.URL.Query().Get("window"); ws != "" {
		if parsed, err := strconv.Atoi(ws); err == nil && parsed > 0 {
			windowSeconds = parsed
		}
	}

	// The service chooses a bounded default based on the requested time span.
	sampleInterval := 0
	if si := r.URL.Query().Get("interval"); si != "" {
		if parsed, err := strconv.Atoi(si); err == nil && parsed > 0 {
			sampleInterval = parsed
		}
	}

	view := models.TimelineView(r.URL.Query().Get("view"))
	timeline, err := h.monitorSvc.GetMetricsTimelineView(ctx, windowSeconds, sampleInterval, view)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}

	httputil.SafeProtoJSON(w, h.log, r, convert.TimelineView(timeline, view))
}

// handleRemoteMetricsTimeline reads history from the selected machine's own
// System Monitor repository. Relaying the typed request keeps the machine
// boundary explicit and avoids combining samples from unrelated hosts.
func (h *MetricsHandler) handleRemoteMetricsTimeline(w http.ResponseWriter, r *http.Request, nodeID string) {
	if h.bridge == nil {
		http.Error(w, "Bridge client is unavailable", http.StatusServiceUnavailable)
		return
	}
	windowSeconds := 120
	if raw := r.URL.Query().Get("window"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			http.Error(w, "invalid timeline window", http.StatusBadRequest)
			return
		}
		if parsed > 0 {
			windowSeconds = int(parsed)
		}
	}
	// Preserve an omitted interval across the machine relay so the selected
	// host applies the same window-aware resolution policy locally.
	sampleInterval := 0
	if raw := r.URL.Query().Get("interval"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			http.Error(w, "invalid timeline interval", http.StatusBadRequest)
			return
		}
		if parsed > 0 {
			sampleInterval = int(parsed)
		}
	}
	const maxProtoInt32 = int64(1<<31 - 1)
	if int64(windowSeconds) > maxProtoInt32 || int64(sampleInterval) > maxProtoInt32 {
		http.Error(w, "timeline window and interval must fit the remote protocol", http.StatusBadRequest)
		return
	}
	callCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	baseURL, err := h.bridge.ScenarioURL(callCtx, nodeID, "system-monitor")
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	client := metricsconnect.NewMetricsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	window := int32(windowSeconds)
	var interval *int32
	if sampleInterval > 0 {
		value := int32(sampleInterval)
		interval = &value
	}
	view := models.TimelineView(r.URL.Query().Get("view"))
	resp, err := client.GetMetricsTimeline(callCtx, connect.NewRequest(&metricspb.GetMetricsTimelineRequest{
		WindowSeconds:         &window,
		SampleIntervalSeconds: interval,
		FleetSummary:          view == models.TimelineFleet,
		ChartSummary:          view == models.TimelineChart || view == models.TimelineNetwork,
		IncludeInterfaceRates: view == models.TimelineNetwork,
	}))
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetTimeline() == nil {
		h.handleNodeClientError(w, r, errors.New("remote metrics timeline response was empty"))
		return
	}
	timeline := resp.Msg.GetTimeline()
	// Older peers ignore unknown request fields. Strip unrequested interface
	// details here too during a rolling upgrade.
	if view == models.TimelineFleet {
		for i, s := range timeline.Samples {
			timeline.Samples[i] = &metricspb.MetricTimelineSample{CycleId: s.GetCycleId(), Timestamp: s.GetTimestamp(), Cpu: s.GetCpu(), Memory: s.GetMemory()}
		}
	}
	if view == models.TimelineChart || view == models.TimelineNetwork {
		for _, sample := range timeline.Samples {
			if sample == nil {
				continue
			}
			if view == models.TimelineChart {
				sample.NetworkInterfaces = nil
				continue
			}
			for i, nic := range sample.NetworkInterfaces {
				sample.NetworkInterfaces[i] = convert.InterfaceRates(nic.GetName(), nic.GetReceiveBytesPerSecond(), nic.GetTransmitBytesPerSecond(), nic.GetReceivePacketsPerSecond(), nic.GetTransmitPacketsPerSecond())
			}
		}
	}
	httputil.SafeProtoJSON(w, h.log, r, timeline)
}

// HandleGetDetailedMetrics handles GET /api/v1/metrics/detailed.
func (h *MetricsHandler) HandleGetDetailedMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteDetailedMetrics(w, r, nodeID)
		return
	}

	metrics, err := h.monitorSvc.GetDetailedMetrics(ctx)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}

	httputil.SafeProtoJSON(w, h.log, r, convert.DetailedMetricsToProto(metrics))
}

func (h *MetricsHandler) handleRemoteDetailedMetrics(w http.ResponseWriter, r *http.Request, nodeID string) {
	if h.bridge == nil {
		http.Error(w, "Bridge client is unavailable", http.StatusServiceUnavailable)
		return
	}
	callCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	baseURL, err := h.bridge.ScenarioURL(callCtx, nodeID, "system-monitor")
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	client := metricsconnect.NewMetricsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	resp, err := client.GetDetailedMetrics(callCtx, connect.NewRequest(&metricspb.GetDetailedMetricsRequest{}))
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetMetrics() == nil {
		h.handleNodeClientError(w, r, errors.New("remote detailed metrics response was empty"))
		return
	}
	httputil.SafeProtoJSON(w, h.log, r, resp.Msg.GetMetrics())
}

// HandleGetProcessMonitor handles GET /api/v1/metrics/processes.
func (h *MetricsHandler) HandleGetProcessMonitor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteProcessMonitor(w, r, nodeID)
		return
	}

	data, err := h.monitorSvc.GetProcessMonitorData(ctx)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}

	httputil.SafeProtoJSON(w, h.log, r, convert.ProcessMonitorDataToProto(data))
}

func (h *MetricsHandler) handleRemoteProcessMonitor(w http.ResponseWriter, r *http.Request, nodeID string) {
	if h.bridge == nil {
		http.Error(w, "Bridge client is unavailable", http.StatusServiceUnavailable)
		return
	}
	callCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	baseURL, err := h.bridge.ScenarioURL(callCtx, nodeID, "system-monitor")
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	client := metricsconnect.NewMetricsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	resp, err := client.GetProcessMonitor(callCtx, connect.NewRequest(&metricspb.GetProcessMonitorRequest{}))
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetData() == nil {
		h.handleNodeClientError(w, r, errors.New("remote process monitor response was empty"))
		return
	}
	httputil.SafeProtoJSON(w, h.log, r, resp.Msg.GetData())
}

// processTimelineEntryJSON is the wire shape for one ranked consumer. The
// Connect response exposes the same swap evidence to typed callers.
type processTimelineEntryJSON struct {
	Owner               string  `json:"owner"`
	Comm                string  `json:"comm"`
	PID                 int     `json:"pid,omitempty"`
	Aggregated          bool    `json:"aggregated"`
	CPUPct              float64 `json:"cpu_pct"`
	CPUSeconds          float64 `json:"cpu_seconds"`
	MaxCPUPct           float64 `json:"max_cpu_pct"`
	RSSKB               int64   `json:"rss_kb"`
	SwapKB              int64   `json:"swap_kb"`
	SwapMeasuredSamples int64   `json:"swap_measured_samples"`
	SwapUnknownSamples  int64   `json:"swap_unknown_samples"`
	GPUVRAMMB           float64 `json:"gpu_vram_mb"`
	SampleCount         int64   `json:"sample_count"`
	FirstSeen           string  `json:"first_seen,omitempty"`
	LastSeen            string  `json:"last_seen,omitempty"`
	SwapCoverageStart   string  `json:"swap_coverage_start,omitempty"`
	SwapCoverageEnd     string  `json:"swap_coverage_end,omitempty"`
}

type processTimelineResponseJSON struct {
	WindowSeconds int                        `json:"window_seconds"`
	StartUTC      string                     `json:"start_utc,omitempty"`
	EndUTC        string                     `json:"end_utc,omitempty"`
	Owner         string                     `json:"owner,omitempty"`
	Top           int                        `json:"top"`
	Rank          string                     `json:"rank"`
	Count         int                        `json:"count"`
	Entries       []processTimelineEntryJSON `json:"entries"`
}

type processSampleJSON struct {
	Timestamp            string  `json:"timestamp"`
	Owner                string  `json:"owner"`
	Comm                 string  `json:"comm"`
	PID                  int     `json:"pid"`
	CPUPct               float64 `json:"cpu_pct"`
	CPUSeconds           float64 `json:"cpu_seconds"`
	CPUSecondsStatus     string  `json:"cpu_seconds_status,omitempty"`
	CPUSecondsReason     string  `json:"cpu_seconds_reason,omitempty"`
	RSSKB                int64   `json:"rss_kb"`
	SwapKB               int64   `json:"swap_kb"`
	MajorFaultsPerSecond float64 `json:"major_faults_per_second"`
	MetricsStatus        string  `json:"metrics_status,omitempty"`
	MetricsReason        string  `json:"metrics_reason,omitempty"`
	Threads              int     `json:"threads"`
	GPUVRAMMB            float64 `json:"gpu_vram_mb"`
}

type processSamplesResponseJSON struct {
	StartUTC            string              `json:"start_utc"`
	EndUTC              string              `json:"end_utc"`
	Owner               string              `json:"owner"`
	Limit               int                 `json:"limit"`
	RawRetentionSeconds int64               `json:"raw_retention_seconds"`
	Count               int                 `json:"count"`
	Truncated           bool                `json:"truncated"`
	Samples             []processSampleJSON `json:"samples"`
}

// HandleGetProcessTimeline handles GET /api/v1/metrics/processes/timeline. Query
// params: window (duration, default 5m) or start_utc/end_utc (RFC3339 range),
// owner (scenario filter), top (int). Explicit ranges are capped at 24h.
// It returns ranked consumers over the window, grouped by owner/scenario —
// the standing replacement for the manual `ps`/`top` forensic.
func (h *MetricsHandler) HandleGetProcessTimeline(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	startText, endText := query.Get("start_utc"), query.Get("end_utc")
	if (startText == "") != (endText == "") || (startText != "" && query.Get("window") != "") {
		httputil.HandleError(w, h.log, r, apierrors.Validation("start_utc/end_utc", "provide both timestamps and omit window"))
		return
	}

	window := 5 * time.Minute
	if ws := query.Get("window"); ws != "" {
		if parsed, err := time.ParseDuration(ws); err == nil && parsed > 0 {
			window = parsed
		} else if secs, err := strconv.Atoi(ws); err == nil && secs > 0 {
			// Accept a bare integer as seconds for parity with /metrics/timeline.
			window = time.Duration(secs) * time.Second
		}
	}

	owner := query.Get("owner")

	top := 20
	if t := query.Get("top"); t != "" {
		if parsed, err := strconv.Atoi(t); err == nil && parsed > 0 {
			top = parsed
		}
	}

	rank := query.Get("rank")
	if rank != "rss" && rank != "gpu" && rank != "cpu_seconds" && rank != "swap" {
		rank = "cpu"
	}
	var entries []repository.ProcessTimelineEntry
	var err error
	var startUTC, endUTC string
	if startText != "" {
		start, startErr := time.Parse(time.RFC3339Nano, startText)
		end, endErr := time.Parse(time.RFC3339Nano, endText)
		if startErr != nil || endErr != nil || !validProcessRange(start, end) {
			httputil.HandleError(w, h.log, r, apierrors.Validation("start_utc/end_utc", "must be valid RFC3339 timestamps with end after start and a range no longer than 24 hours"))
			return
		}
		startUTC, endUTC = start.UTC().Format(time.RFC3339Nano), end.UTC().Format(time.RFC3339Nano)
		window = end.Sub(start)
		entries, err = h.monitorSvc.GetProcessTimelineInRange(ctx, start, end, owner, top, rank)
	} else {
		entries, err = h.monitorSvc.GetProcessTimelineRanked(ctx, window, owner, top, rank)
	}
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}

	out := make([]processTimelineEntryJSON, 0, len(entries))
	for _, e := range entries {
		row := processTimelineEntryJSON{
			Owner:               e.Owner,
			Comm:                e.Comm,
			PID:                 e.PID,
			Aggregated:          e.Aggregated,
			CPUPct:              e.CPUPct,
			CPUSeconds:          e.CPUSeconds,
			MaxCPUPct:           e.MaxCPUPct,
			RSSKB:               e.RSSKB,
			SwapKB:              e.SwapKB,
			SwapMeasuredSamples: e.SwapMeasuredSamples,
			SwapUnknownSamples:  e.SwapUnknownSamples,
			GPUVRAMMB:           e.GPUVRAMMB,
			SampleCount:         e.SampleCount,
		}
		if !e.FirstSeen.IsZero() {
			row.FirstSeen = e.FirstSeen.UTC().Format(time.RFC3339)
		}
		if !e.LastSeen.IsZero() {
			row.LastSeen = e.LastSeen.UTC().Format(time.RFC3339)
		}
		if !e.SwapCoverageStart.IsZero() {
			row.SwapCoverageStart = e.SwapCoverageStart.UTC().Format(time.RFC3339)
		}
		if !e.SwapCoverageEnd.IsZero() {
			row.SwapCoverageEnd = e.SwapCoverageEnd.UTC().Format(time.RFC3339)
		}
		out = append(out, row)
	}

	httputil.JSON(w, processTimelineResponseJSON{ //nolint:errcheck // response write failure cannot be recovered after disconnect
		WindowSeconds: int(window.Seconds()),
		StartUTC:      startUTC,
		EndUTC:        endUTC,
		Owner:         owner,
		Top:           top,
		Rank:          rank,
		Count:         len(out),
		Entries:       out,
	})
}

// HandleGetProcessSamples returns timestamped raw process observations for one
// owner and an exact bounded half-open time interval. Command lines and working
// directories are deliberately excluded from this forensic projection.
func (h *MetricsHandler) HandleGetProcessSamples(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	startText, endText, owner := query.Get("start_utc"), query.Get("end_utc"), strings.TrimSpace(query.Get("owner"))
	if startText == "" || endText == "" || owner == "" || query.Get("window") != "" {
		httpErr := apierrors.Validation("start_utc/end_utc/owner", "provide an exact timestamp range and one owner")
		httputil.HandleError(w, h.log, r, httpErr)
		return
	}
	start, startErr := time.Parse(time.RFC3339Nano, startText)
	end, endErr := time.Parse(time.RFC3339Nano, endText)
	if startErr != nil || endErr != nil || !validProcessRange(start, end) {
		httpErr := apierrors.Validation("start_utc/end_utc", "must be valid RFC3339 timestamps with end after start and a range no longer than 24 hours")
		httputil.HandleError(w, h.log, r, httpErr)
		return
	}
	limit := services.DefaultProcessSampleQueryLimit
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > services.MaxProcessSampleQueryLimit {
			httpErr := apierrors.Validation("limit", "must be a positive integer no greater than the supported maximum")
			httputil.HandleError(w, h.log, r, httpErr)
			return
		}
		limit = parsed
	}
	rows, truncated, err := h.monitorSvc.GetProcessSamplesInRange(r.Context(), start, end, owner, limit)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	out := make([]processSampleJSON, 0, len(rows))
	for _, sample := range rows {
		out = append(out, processSampleJSON{
			Timestamp:            sample.Timestamp.UTC().Format(time.RFC3339Nano),
			Owner:                sample.Owner,
			Comm:                 sample.Comm,
			PID:                  sample.PID,
			CPUPct:               sample.CPUPct,
			CPUSeconds:           sample.CPUSeconds,
			CPUSecondsStatus:     sample.CPUSecondsStatus,
			CPUSecondsReason:     sample.CPUSecondsReason,
			RSSKB:                sample.RSSKB,
			SwapKB:               sample.SwapKB,
			MajorFaultsPerSecond: sample.MajorFaultsPerSecond,
			MetricsStatus:        sample.MetricsStatus,
			MetricsReason:        sample.MetricsReason,
			Threads:              sample.Threads,
			GPUVRAMMB:            sample.GPUVRAMMB,
		})
	}
	rawRetentionSeconds := int64(0)
	if h.config != nil {
		rawRetentionSeconds = int64(h.config.Monitoring.RawRetention.Seconds())
	}
	httputil.JSON(w, processSamplesResponseJSON{
		StartUTC:            start.UTC().Format(time.RFC3339Nano),
		EndUTC:              end.UTC().Format(time.RFC3339Nano),
		Owner:               owner,
		Limit:               limit,
		RawRetentionSeconds: rawRetentionSeconds,
		Count:               len(out),
		Truncated:           truncated,
		Samples:             out,
	})
}

// HandleGetInfrastructureMonitor handles GET /api/v1/metrics/infrastructure.
func (h *MetricsHandler) HandleGetInfrastructureMonitor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteInfrastructureMonitor(w, r, nodeID)
		return
	}

	data, err := h.monitorSvc.GetInfrastructureMonitorData(ctx)
	if err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}

	httputil.SafeProtoJSON(w, h.log, r, convert.InfrastructureMonitorDataToProto(data))
}

func (h *MetricsHandler) handleRemoteInfrastructureMonitor(w http.ResponseWriter, r *http.Request, nodeID string) {
	if h.bridge == nil {
		http.Error(w, "Bridge client is unavailable", http.StatusServiceUnavailable)
		return
	}
	callCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	baseURL, err := h.bridge.ScenarioURL(callCtx, nodeID, "system-monitor")
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	client := metricsconnect.NewMetricsServiceClient(h.bridge.ConnectTransport(callCtx, baseURL), baseURL, readingGuard(r, h.bridge, nodeID))
	resp, err := client.GetInfrastructureMonitor(callCtx, connect.NewRequest(&metricspb.GetInfrastructureMonitorRequest{}))
	if err != nil {
		h.handleNodeClientError(w, r, err)
		return
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetData() == nil {
		h.handleNodeClientError(w, r, errors.New("remote infrastructure response was empty"))
		return
	}
	httputil.SafeProtoJSON(w, h.log, r, resp.Msg.GetData())
}

func connectError(err error) error {
	var apiErr *apierrors.APIError
	if errors.As(err, &apiErr) {
		return connect.NewError(apiErrorCode(apiErr.Category), err)
	}
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

func apiErrorCode(category apierrors.Category) connect.Code {
	switch category {
	case apierrors.CategoryValidation:
		return connect.CodeInvalidArgument
	case apierrors.CategoryUnauthorized:
		return connect.CodeUnauthenticated
	case apierrors.CategoryForbidden:
		return connect.CodePermissionDenied
	case apierrors.CategoryNotFound:
		return connect.CodeNotFound
	case apierrors.CategoryConflict:
		return connect.CodeAborted
	case apierrors.CategoryCooldown:
		return connect.CodeResourceExhausted
	case apierrors.CategoryUnavailable:
		return connect.CodeUnavailable
	default:
		return connect.CodeInternal
	}
}
