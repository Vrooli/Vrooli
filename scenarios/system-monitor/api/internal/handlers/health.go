package handlers

// DOC: docs/reference/api-endpoints.md#health

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/storage"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	healthpb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/health"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/healthutil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
)

// HealthHandler handles health check requests
type HealthHandler struct {
	config      *config.Config
	monitorSvc  MonitorQuerier
	settingsMgr SettingsProvider
}

type selfMetricsProvider interface {
	SelfMetrics() map[string]interface{}
}

// NewHealthHandler creates a new health handler
func NewHealthHandler(cfg *config.Config, monitorSvc MonitorQuerier, settingsMgr SettingsProvider) *HealthHandler {
	return &HealthHandler{
		config:      cfg,
		monitorSvc:  monitorSvc,
		settingsMgr: settingsMgr,
	}
}

// Handle processes health check requests
func (h *HealthHandler) Handle(w http.ResponseWriter, r *http.Request) {
	httputil.JSON(w, h.buildHealthResponse(r.Context())) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// Health handles the typed Connect-RPC health contract while preserving the
// same source data as the REST health probes.
func (h *HealthHandler) Health(ctx context.Context, _ *connect.Request[healthpb.HealthRequest]) (*connect.Response[healthpb.HealthResponse], error) {
	return connect.NewResponse(h.healthResponseToProto(h.buildHealthResponse(ctx))), nil
}

// buildHealthResponse serves the shared api-core/health envelope, so the response
// carries the lifecycle build and start identity the control plane verifies, and
// adds the monitor-specific fields the UI and CLI read at the top level.
func (h *HealthHandler) buildHealthResponse(ctx context.Context) map[string]interface{} {
	processorActive, maintenanceState := true, "unknown"
	if h.settingsMgr != nil {
		processorActive = h.settingsMgr.IsActive()
		maintenanceState = h.settingsMgr.GetMaintenanceState()
	}

	builder := health.New(h.config.Server.ServiceName).
		Version(h.config.Server.Version).
		Check(dependencyChecker("metrics_collection", func() map[string]interface{} { return h.checkMetricsCollection(ctx) }), health.Optional).
		Check(dependencyChecker("investigation_system", h.checkInvestigationSystem), health.Optional).
		Check(dependencyChecker("ollama", h.checkOllama), health.Optional)
	if identity := strings.TrimSpace(h.config.Health.BuildIdentity); identity != "" {
		builder = builder.BuildIdentity(identity)
	}
	if h.config.Alerts.EnableWebhooks && h.config.Alerts.WebhookURL != "" {
		builder = builder.Check(dependencyChecker("webhooks", h.checkWebhookEndpoint), health.Optional)
	}
	if h.config.Resources.NodeRedURL != "" {
		builder = builder.Check(dependencyChecker("node_red", h.checkNodeRed), health.Optional)
	}
	if metrics, err := h.monitorSvc.GetCurrentMetrics(ctx); err == nil && metrics != nil {
		builder = builder.
			Metric("cpu_usage_percent", func(time.Time) any { return metrics.CPUUsage }).
			Metric("memory_usage_percent", func(time.Time) any { return metrics.MemoryUsage }).
			Metric("active_monitoring", func(time.Time) any { return processorActive })
	}
	if provider, ok := h.monitorSvc.(selfMetricsProvider); ok {
		builder = builder.Metric("self", func(time.Time) any { return provider.SelfMetrics() })
	}

	recorder := httptest.NewRecorder()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/health", nil)
	builder.Handler()(recorder, request)
	response := map[string]interface{}{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		response = map[string]interface{}{"status": "unhealthy", "readiness": false, "service": h.config.Server.ServiceName}
	}
	response["processor_active"] = processorActive
	response["maintenance_state"] = maintenanceState
	return response
}

// dependencyChecker adapts a dependency probe that reports a healthutil result
// map into an api-core health checker.
func dependencyChecker(name string, probe func() map[string]interface{}) health.Checker {
	return health.CheckerFunc(func(context.Context) health.CheckResult {
		result := probe()
		connected, _ := result["connected"].(bool)
		check := health.CheckResult{Name: name, Connected: connected}
		if detail, ok := result["error"].(map[string]interface{}); ok {
			retryable, _ := detail["retryable"].(bool)
			check.Error = health.NewErrorDetail(stringValue(detail["code"]), stringValue(detail["message"]), stringValue(detail["category"]), retryable)
		}
		return check
	})
}

func (h *HealthHandler) healthResponseToProto(response map[string]interface{}) *healthpb.HealthResponse {
	return &healthpb.HealthResponse{
		Status:           healthStatusToProto(stringValue(response["status"])),
		Service:          stringValue(response["service"]),
		Timestamp:        stringValue(response["timestamp"]),
		Readiness:        boolValue(response["readiness"]),
		Version:          stringValue(response["version"]),
		ProcessorActive:  boolValue(response["processor_active"]),
		MaintenanceState: stringValue(response["maintenance_state"]),
		Dependencies:     mapToProtoJSONValues(mapValue(response["dependencies"])),
		Metrics:          mapToProtoJSONValues(mapValue(response["metrics"])),
	}
}

func healthStatusToProto(status string) commonv1.HealthStatus {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "healthy":
		return commonv1.HealthStatus_HEALTH_STATUS_HEALTHY
	case "degraded":
		return commonv1.HealthStatus_HEALTH_STATUS_DEGRADED
	case "unhealthy":
		return commonv1.HealthStatus_HEALTH_STATUS_UNHEALTHY
	default:
		return commonv1.HealthStatus_HEALTH_STATUS_UNSPECIFIED
	}
}

func mapToProtoJSONValues(values map[string]interface{}) map[string]*commonv1.JsonValue {
	out := make(map[string]*commonv1.JsonValue, len(values))
	for key, value := range values {
		out[key] = interfaceToProtoJSONValue(value)
	}
	return out
}

func interfaceToProtoJSONValue(value interface{}) *commonv1.JsonValue {
	switch typed := value.(type) {
	case nil:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_NullValue{NullValue: structpb.NullValue_NULL_VALUE}}
	case bool:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_BoolValue{BoolValue: typed}}
	case string:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: typed}}
	case int:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_IntValue{IntValue: int64(typed)}}
	case int64:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_IntValue{IntValue: typed}}
	case float64:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_DoubleValue{DoubleValue: typed}}
	case map[string]interface{}:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_ObjectValue{ObjectValue: &commonv1.JsonObject{Fields: mapToProtoJSONValues(typed)}}}
	case []interface{}:
		values := make([]*commonv1.JsonValue, 0, len(typed))
		for _, item := range typed {
			values = append(values, interfaceToProtoJSONValue(item))
		}
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_ListValue{ListValue: &commonv1.JsonList{Values: values}}}
	default:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: fmt.Sprint(typed)}}
	}
}

func stringValue(value interface{}) string {
	if typed, ok := value.(string); ok {
		return typed
	}
	return ""
}

func boolValue(value interface{}) bool {
	if typed, ok := value.(bool); ok {
		return typed
	}
	return false
}

func mapValue(value interface{}) map[string]interface{} {
	if typed, ok := value.(map[string]interface{}); ok {
		return typed
	}
	return nil
}

// checkMetricsCollection tests the core system monitoring capability
func (h *HealthHandler) checkMetricsCollection(ctx context.Context) map[string]interface{} {
	result := healthutil.NewResult()

	// Test if we can collect system metrics
	metrics, err := h.monitorSvc.GetCurrentMetrics(ctx)
	if err != nil {
		return healthutil.WithError(result, "METRICS_COLLECTION_FAILED",
			fmt.Sprintf("Cannot collect system metrics: %v", err), "resource", true)
	}

	if metrics == nil {
		return healthutil.WithError(result, "METRICS_NULL",
			"Metrics collection returned null data", "internal", true)
	}

	result["latency_ms"] = nil // Could measure collection time if needed
	return healthutil.MarkConnected(result)
}

// checkInvestigationSystem tests the investigation file system access
func (h *HealthHandler) checkInvestigationSystem() map[string]interface{} {
	result := healthutil.NewResult()
	resolver, err := storage.NewResolver(storage.ResolverConfig{})
	if err != nil {
		return healthutil.WithError(result, "SCENARIO_ROOT_RESOLUTION",
			fmt.Sprintf("Cannot create storage resolver: %v", err), "resource", false)
	}
	investigationsDir, err := storage.EnsureClassDir(resolver, storage.Options{ScenarioID: "system-monitor"}, storage.ClassState, 0o755)
	if err != nil {
		return healthutil.WithError(result, "INVESTIGATION_DIR_ACCESS",
			fmt.Sprintf("Cannot access investigation state: %v", err), "resource", false)
	}
	if _, err := os.Stat(filepath.Join(investigationsDir, "investigations")); err != nil && !os.IsNotExist(err) {
		return healthutil.WithError(result, "INVESTIGATION_OVERLAY_ACCESS",
			fmt.Sprintf("Cannot inspect investigation overlay: %v", err), "resource", false)
	}

	return healthutil.MarkConnected(result)
}

// checkNodeRed tests Node-RED connectivity
func (h *HealthHandler) checkNodeRed() map[string]interface{} {
	result := healthutil.NewResult()
	target, err := parseHealthDependencyURL(h.config.Resources.NodeRedURL)
	if err != nil {
		return healthutil.WithError(result, "NODE_RED_URL_INVALID", err.Error(), "configuration", true)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodGet, target.String(), nil)
	if err != nil {
		return healthutil.WithError(result, "NODE_RED_REQUEST_INVALID", err.Error(), "configuration", true)
	}
	// #nosec G704 -- the URL is validated as an operator-configured HTTP(S) dependency before the request.
	resp, err := client.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "connection refused") {
			return healthutil.WithError(result, "CONNECTION_REFUSED",
				"Node-RED service not running", "network", true)
		}
		return healthutil.WithError(result, "NODE_RED_CONNECTION_FAILED",
			fmt.Sprintf("Cannot connect to Node-RED: %v", err), "network", true)
	}
	defer resp.Body.Close()

	result["latency_ms"] = nil // Could measure if needed
	return healthutil.MarkConnected(result)
}

// checkOllama tests Ollama over its HTTP health surface. Health handlers must
// not fork a control-plane CLI: that turns every liveness request into a
// process-creation event and makes the handler unavailable when the CLI is.
func (h *HealthHandler) checkOllama() map[string]interface{} {
	result := healthutil.NewResult()
	base := strings.TrimRight(h.config.Health.OllamaBaseURL, "/")
	if base == "" {
		base = "http://127.0.0.1:11434"
	}
	target, err := parseHealthDependencyURL(base)
	if err != nil {
		return healthutil.WithError(result, "OLLAMA_URL_INVALID", err.Error(), "configuration", true)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// #nosec G704 -- target was validated as an operator-configured HTTP(S) dependency above.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.JoinPath("api/tags").String(), nil)
	if err != nil {
		return healthutil.WithError(result, "OLLAMA_CONNECTION_FAILED", err.Error(), "network", true)
	}
	// #nosec G704 -- the URL is validated as an operator-configured HTTP(S) dependency before the request.
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return healthutil.WithError(result, "OLLAMA_CONNECTION_FAILED",
			fmt.Sprintf("Ollama HTTP health request failed: %v", err), "network", true)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return healthutil.WithError(result, "OLLAMA_CONNECTION_FAILED", fmt.Sprintf("Ollama returned HTTP %d", resp.StatusCode), "network", true)
	}
	return healthutil.MarkConnected(result)
}

func parseHealthDependencyURL(raw string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("dependency URL is invalid: %w", err)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("dependency URL must use http or https")
	}
	if target.Hostname() == "" || target.User != nil {
		return nil, fmt.Errorf("dependency URL must contain a host and no user credentials")
	}
	return target, nil
}

// checkWebhookEndpoint tests webhook URL accessibility without sending an alert.
func (h *HealthHandler) checkWebhookEndpoint() map[string]interface{} {
	result := healthutil.NewResult()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Head(h.config.Alerts.WebhookURL)
	if err != nil {
		return healthutil.WithError(result, "WEBHOOK_UNREACHABLE",
			fmt.Sprintf("Webhook URL unreachable: %v", err), "network", true)
	}
	defer resp.Body.Close()
	return healthutil.MarkConnected(result)
}
