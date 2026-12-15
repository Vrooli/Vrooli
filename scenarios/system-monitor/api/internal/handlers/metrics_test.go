package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	handlermocks "github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers/mocks"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/testutil"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestGetCurrentMetrics_Success(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().
		WithCurrentMetrics(&models.MetricsResponse{
			CPUUsage:       42.5,
			MemoryUsage:    65.3,
			TCPConnections: 120,
			Timestamp:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}).
		WithActive(true)

	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil)
	w := httptest.NewRecorder()

	handler.HandleGetCurrentMetrics(w, req)
	testutil.AssertStatusCode(t, w.Code, http.StatusOK)

	// Verify JSON contains expected fields.
	body := testutil.DecodeJSONBody[map[string]interface{}](t, w.Body.Bytes())
	if body["cpuUsage"] == nil && body["cpu_usage"] == nil {
		t.Error("expected cpuUsage or cpu_usage in response")
	}
}

func TestGetCurrentMetrics_Fresh(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().
		WithCurrentMetrics(&models.MetricsResponse{
			CPUUsage:    10.0,
			MemoryUsage: 20.0,
			Timestamp:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}).
		WithFreshMetrics(&models.MetricsResponse{
			CPUUsage:    55.5,
			MemoryUsage: 77.7,
			Timestamp:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}).
		WithActive(true)

	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current?fresh=true", nil)
	w := httptest.NewRecorder()

	handler.HandleGetCurrentMetrics(w, req)
	testutil.AssertStatusCode(t, w.Code, http.StatusOK)
}

func TestGetCurrentMetrics_Error(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().WithError(fmt.Errorf("collection failed"))
	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil)
	w := httptest.NewRecorder()

	handler.HandleGetCurrentMetrics(w, req)
	testutil.AssertStatusCode(t, w.Code, http.StatusInternalServerError)
}

// brokenResponseWriter simulates a ResponseWriter whose Write method fails.
type brokenResponseWriter struct {
	header http.Header
}

func newBrokenResponseWriter() *brokenResponseWriter {
	return &brokenResponseWriter{header: make(http.Header)}
}

func (w *brokenResponseWriter) Header() http.Header         { return w.header }
func (w *brokenResponseWriter) WriteHeader(_ int)           {}
func (w *brokenResponseWriter) Write(_ []byte) (int, error) { return 0, fmt.Errorf("broken pipe") }

func TestGetCurrentMetrics_WriteError_NoPanic(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().
		WithCurrentMetrics(&models.MetricsResponse{
			CPUUsage:    42.5,
			MemoryUsage: 65.3,
			Timestamp:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}).
		WithActive(true)

	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil)
	w := newBrokenResponseWriter()

	// This should not panic even though Write returns an error.
	handler.HandleGetCurrentMetrics(w, req)
}

type machineRegistryServer struct {
	registryconnect.UnimplementedNodeRegistryServiceHandler
}

func (machineRegistryServer) ListNodes(context.Context, *connect.Request[registryv1.ListNodesRequest]) (*connect.Response[registryv1.ListNodesResponse], error) {
	return connect.NewResponse(&registryv1.ListNodesResponse{Nodes: []*registryv1.Node{{
		Id: "minimouse", Name: "minimouse", Os: "darwin", Arch: "amd64", Online: true,
		HeartbeatFresh: true, ChannelHeld: true, ProtocolCompatible: true, Dispatchable: true,
		Scopes: []string{"system-monitor:read", "system-monitor:write", "vrooli-bridge:read", "vrooli-bridge:write"},
		Status: registryv1.NodeStatus_NODE_STATUS_ONLINE, LastSeenAt: timestamppb.Now(),
	}}}), nil
}

func TestRemoteMetricsAndMachinesUseSharedNodeClient(t *testing.T) {
	registryPath, registryHandler := registryconnect.NewNodeRegistryServiceHandler(machineRegistryServer{})
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, registryPath):
			registryHandler.ServeHTTP(w, r)
		case r.URL.Path == "/api/v1/targets/minimouse/scenarios/system-monitor/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics":
			payload, err := proto.Marshal(&metricspb.GetCurrentMetricsResponse{Metrics: &metricspb.MetricsResponse{CpuUsage: 12.5}})
			if err != nil {
				t.Fatalf("marshal remote metrics: %v", err)
			}
			w.Header().Set("Content-Type", "application/proto")
			_, _ = w.Write(payload)
		case r.URL.Path == "/api/v1/targets/minimouse/scenarios/system-monitor/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline":
			request := &metricspb.GetMetricsTimelineRequest{}
			body, readErr := io.ReadAll(r.Body)
			if readErr != nil {
				t.Fatalf("read remote timeline request: %v", readErr)
			}
			if err := proto.Unmarshal(body, request); err != nil {
				t.Fatalf("decode remote timeline request: %v", err)
			}
			if request.GetWindowSeconds() != 3600 || request.GetSampleIntervalSeconds() != 30 {
				t.Errorf("remote timeline request = window %d interval %d", request.GetWindowSeconds(), request.GetSampleIntervalSeconds())
			}
			payload, err := proto.Marshal(&metricspb.GetMetricsTimelineResponse{Timeline: &metricspb.MetricsTimelineResponse{
				WindowSeconds: 3600, SampleIntervalSeconds: 30,
				Samples: []*metricspb.MetricTimelineSample{{CpuUsage: 12.5}},
			}})
			if err != nil {
				t.Fatalf("marshal remote timeline: %v", err)
			}
			w.Header().Set("Content-Type", "application/proto")
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer bridge.Close()

	client := nodereach.New(nodereach.Config{BridgeURL: bridge.URL})
	handler := NewMetricsHandler(&config.Config{}, handlermocks.NewMonitorQuerier().WithCurrentMetrics(&models.MetricsResponse{CPUUsage: 7.25}).WithActive(true), slog.Default())
	handler.bridge = client

	machines := httptest.NewRecorder()
	handler.HandleGetMachines(machines, httptest.NewRequest(http.MethodGet, "/api/v1/machines", nil))
	testutil.AssertStatusCode(t, machines.Code, http.StatusOK)
	if !strings.Contains(machines.Body.String(), "minimouse") {
		t.Fatalf("machines response = %s", machines.Body.String())
	}
	if !strings.Contains(machines.Body.String(), "Read and operate; destructive actions withheld") {
		t.Fatalf("machines response omitted the operator-facing grant: %s", machines.Body.String())
	}
	if !strings.Contains(machines.Body.String(), "system-monitor:read") || !strings.Contains(machines.Body.String(), "system-monitor:write") {
		t.Fatalf("machines response omitted concrete grant scopes: %s", machines.Body.String())
	}

	metrics := httptest.NewRecorder()
	local := httptest.NewRecorder()
	handler.HandleGetCurrentMetrics(local, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current?fresh=1", nil))
	testutil.AssertStatusCode(t, local.Code, http.StatusOK)
	remote := httptest.NewRecorder()
	handler.HandleGetCurrentMetrics(remote, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current?node=minimouse&fresh=1", nil))
	testutil.AssertStatusCode(t, remote.Code, http.StatusOK)
	for name, body := range map[string][]byte{"local": local.Body.Bytes(), "minimouse": remote.Body.Bytes()} {
		decoded := &metricspb.MetricsResponse{}
		if err := protojson.Unmarshal(body, decoded); err != nil {
			t.Fatalf("%s metrics response is not the shared MetricsResponse JSON type: %v; body=%s", name, err, body)
		}
	}
	metrics = remote
	if !strings.Contains(metrics.Body.String(), "12.5") {
		t.Fatalf("remote metrics response = %s", metrics.Body.String())
	}
	timeline := httptest.NewRecorder()
	handler.HandleGetMetricsTimeline(timeline, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline?node=minimouse&window=3600&interval=30", nil))
	testutil.AssertStatusCode(t, timeline.Code, http.StatusOK)
	if !strings.Contains(timeline.Body.String(), "12.5") || !strings.Contains(timeline.Body.String(), "3600") {
		t.Fatalf("remote machine timeline response = %s", timeline.Body.String())
	}
}

func TestGetMetricsTimeline_Success(t *testing.T) {
	gpu := 45.0
	mock := handlermocks.NewMonitorQuerier().
		WithTimelineResponse(&models.MetricsTimelineResponse{
			WindowSeconds:         120,
			SampleIntervalSeconds: 5,
			Samples: []models.MetricTimelineSample{
				{
					Timestamp:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					CPUUsage:       42.5,
					MemoryUsage:    65.3,
					TCPConnections: 120,
					GPUUsage:       &gpu,
				},
				{
					Timestamp:      time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC),
					CPUUsage:       44.1,
					MemoryUsage:    66.0,
					TCPConnections: 118,
				},
			},
		})

	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline?window=120", nil)
	w := httptest.NewRecorder()

	handler.HandleGetMetricsTimeline(w, req)
	testutil.AssertStatusCode(t, w.Code, http.StatusOK)

	body := testutil.DecodeJSONBody[map[string]interface{}](t, w.Body.Bytes())
	samples, ok := body["samples"].([]interface{})
	if !ok {
		t.Fatal("expected samples array in response")
	}
	if len(samples) != 2 {
		t.Fatalf("expected 2 samples, got %d", len(samples))
	}
}

func TestGetMetricsTimeline_EmptySamples(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().
		WithTimelineResponse(&models.MetricsTimelineResponse{
			WindowSeconds:         120,
			SampleIntervalSeconds: 5,
			Samples:               []models.MetricTimelineSample{},
		})

	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline", nil)
	w := httptest.NewRecorder()

	handler.HandleGetMetricsTimeline(w, req)
	testutil.AssertStatusCode(t, w.Code, http.StatusOK)
}

func TestGetMetricsTimeline_CustomWindow(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().
		WithTimelineResponse(&models.MetricsTimelineResponse{
			WindowSeconds:         300,
			SampleIntervalSeconds: 10,
			Samples:               []models.MetricTimelineSample{},
		})

	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline?window=300&interval=10", nil)
	w := httptest.NewRecorder()

	handler.HandleGetMetricsTimeline(w, req)
	testutil.AssertStatusCode(t, w.Code, http.StatusOK)
}

func TestGetMetricsTimeline_Error(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().WithError(fmt.Errorf("timeline retrieval failed"))
	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline?window=120", nil)
	w := httptest.NewRecorder()

	handler.HandleGetMetricsTimeline(w, req)
	testutil.AssertStatusCode(t, w.Code, http.StatusInternalServerError)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRemoteMetricsTimelineRelaysWindowAndReturnsRemoteEvidence(t *testing.T) {
	transportCalls := 0
	bridgeHTTP := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		transportCalls++
		if !strings.HasSuffix(req.URL.Path, "/targets/machine-a/scenarios/system-monitor/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline") {
			return nil, fmt.Errorf("unexpected relay target: %s", req.URL)
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		request := &metricspb.GetMetricsTimelineRequest{}
		if err := proto.Unmarshal(body, request); err != nil {
			return nil, err
		}
		if request.GetWindowSeconds() != 7200 || request.GetSampleIntervalSeconds() != 60 {
			return nil, fmt.Errorf("relayed timeline window=%d interval=%d", request.GetWindowSeconds(), request.GetSampleIntervalSeconds())
		}
		payload, err := proto.Marshal(&metricspb.GetMetricsTimelineResponse{Timeline: &metricspb.MetricsTimelineResponse{
			WindowSeconds: 7200, SampleIntervalSeconds: 60,
			Samples: []*metricspb.MetricTimelineSample{{CpuUsage: 81.5}},
		}})
		if err != nil {
			return nil, err
		}
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/proto"}},
			Body: io.NopCloser(strings.NewReader(string(payload))), Request: req,
		}, nil
	})}
	handler := NewMetricsHandler(&config.Config{}, handlermocks.NewMonitorQuerier(), slog.Default())
	handler.bridge = nodereach.New(nodereach.Config{BridgeURL: "http://bridge.invalid", HTTPClient: bridgeHTTP})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline?node=machine-a&window=7200&interval=60", nil)
	handler.HandleGetMetricsTimeline(response, request)
	testutil.AssertStatusCode(t, response.Code, http.StatusOK)
	if !strings.Contains(response.Body.String(), "81.5") || !strings.Contains(response.Body.String(), "7200") {
		t.Fatalf("remote timeline response = %s", response.Body.String())
	}
	tooWide := httptest.NewRecorder()
	handler.HandleGetMetricsTimeline(tooWide, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline?node=machine-a&window=2147483648", nil))
	testutil.AssertStatusCode(t, tooWide.Code, http.StatusBadRequest)
	if transportCalls != 1 {
		t.Fatalf("invalid remote request reached Bridge transport %d times", transportCalls)
	}
}

func TestRemoteMetricsTimelineLeavesResolutionToSelectedMachineWhenOmitted(t *testing.T) {
	bridgeHTTP := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		request := &metricspb.GetMetricsTimelineRequest{}
		if err := proto.Unmarshal(body, request); err != nil {
			return nil, err
		}
		if request.GetWindowSeconds() != 86400 || request.SampleIntervalSeconds != nil {
			return nil, fmt.Errorf("remote timeline request window=%d interval=%v; omitted resolution must stay omitted", request.GetWindowSeconds(), request.SampleIntervalSeconds)
		}
		payload, err := proto.Marshal(&metricspb.GetMetricsTimelineResponse{Timeline: &metricspb.MetricsTimelineResponse{
			WindowSeconds: 86400, SampleIntervalSeconds: 87,
		}})
		if err != nil {
			return nil, err
		}
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/proto"}},
			Body: io.NopCloser(strings.NewReader(string(payload))), Request: req,
		}, nil
	})}
	handler := NewMetricsHandler(&config.Config{}, handlermocks.NewMonitorQuerier(), slog.Default())
	handler.bridge = nodereach.New(nodereach.Config{BridgeURL: "http://bridge.invalid", HTTPClient: bridgeHTTP})
	response := httptest.NewRecorder()
	handler.HandleGetMetricsTimeline(response, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/timeline?node=machine-a&window=86400", nil))
	testutil.AssertStatusCode(t, response.Code, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"window_seconds":86400`) || !strings.Contains(response.Body.String(), `"sample_interval_seconds":87`) {
		t.Fatalf("remote timeline did not preserve effective long-window bounds and cadence: %s", response.Body.String())
	}
}

func TestRemoteDetailedMetricsRelaysToSelectedMachine(t *testing.T) {
	bridgeHTTP := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, "/targets/machine-b/scenarios/system-monitor/vrooli.system_monitor.v1.metrics.MetricsService/GetDetailedMetrics") {
			return nil, fmt.Errorf("unexpected detailed-metrics target: %s", req.URL)
		}
		payload, err := proto.Marshal(&metricspb.GetDetailedMetricsResponse{Metrics: &metricspb.DetailedMetrics{
			CpuDetails: &metricspb.CPUMetrics{Usage: 73.2},
		}})
		if err != nil {
			return nil, err
		}
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/proto"}},
			Body: io.NopCloser(strings.NewReader(string(payload))), Request: req,
		}, nil
	})}
	handler := NewMetricsHandler(&config.Config{}, handlermocks.NewMonitorQuerier(), slog.Default())
	handler.bridge = nodereach.New(nodereach.Config{BridgeURL: "http://bridge.invalid", HTTPClient: bridgeHTTP})
	response := httptest.NewRecorder()
	handler.HandleGetDetailedMetrics(response, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/detailed?node=machine-b", nil))
	testutil.AssertStatusCode(t, response.Code, http.StatusOK)
	if !strings.Contains(response.Body.String(), "73.2") {
		t.Fatalf("remote detailed-metrics response = %s", response.Body.String())
	}
}

func TestRemoteProcessMonitorRelaysToSelectedMachine(t *testing.T) {
	bridgeHTTP := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, "/targets/machine-c/scenarios/system-monitor/vrooli.system_monitor.v1.metrics.MetricsService/GetProcessMonitor") {
			return nil, fmt.Errorf("unexpected process-monitor target: %s", req.URL)
		}
		payload, err := proto.Marshal(&metricspb.GetProcessMonitorResponse{Data: &metricspb.ProcessMonitorData{
			ProcessHealth: &metricspb.ProcessHealthInfo{TotalProcesses: 41},
		}})
		if err != nil {
			return nil, err
		}
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/proto"}},
			Body: io.NopCloser(strings.NewReader(string(payload))), Request: req,
		}, nil
	})}
	handler := NewMetricsHandler(&config.Config{}, handlermocks.NewMonitorQuerier(), slog.Default())
	handler.bridge = nodereach.New(nodereach.Config{BridgeURL: "http://bridge.invalid", HTTPClient: bridgeHTTP})
	response := httptest.NewRecorder()
	handler.HandleGetProcessMonitor(response, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/processes?node=machine-c", nil))
	testutil.AssertStatusCode(t, response.Code, http.StatusOK)
	if !strings.Contains(response.Body.String(), "41") {
		t.Fatalf("remote process-monitor response = %s", response.Body.String())
	}
}

func TestGetDiskDetailConnectReturnsCleanupManagerHandoffAndPassesScanScope(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().
		WithDiskDetail(&models.DiskDetailResponse{
			Partitions: []models.DiskPartitionInfo{
				{
					Device:         "/dev/test",
					MountPoint:     "/",
					SizeBytes:      100,
					UsedBytes:      90,
					AvailableBytes: 10,
					UsePercent:     90,
				},
			},
			ActiveMount: "/",
			Depth:       2,
			Notes:       []string{"Suggested handoff: storage-manager cleanup plan --profile conservative"},
			Timestamp:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		})
	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())

	res, err := handler.GetDiskDetail(context.Background(), connect.NewRequest(&metricspb.GetDiskDetailRequest{
		Mount: "/data", Depth: 3, Limit: 8, IncludeFiles: true,
	}))
	if err != nil {
		t.Fatalf("GetDiskDetail returned error: %v", err)
	}
	if res.Msg.GetData().GetPartitions()[0].GetUsePercent() != 90 {
		t.Fatalf("disk pressure = %v, want 90", res.Msg.GetData().GetPartitions()[0].GetUsePercent())
	}
	notes := res.Msg.GetData().GetNotes()
	if len(notes) != 1 || notes[0] != "Suggested handoff: storage-manager cleanup plan --profile conservative" {
		t.Fatalf("notes = %v, want storage-manager handoff", notes)
	}
	request := mock.LastDiskDetailRequest()
	if request.Mount != "/data" || request.Depth != 3 || request.Limit != 8 || !request.IncludeFiles || request.VolumesOnly {
		t.Fatalf("scan request did not reach monitor service: %+v", request)
	}
	_, err = handler.GetDiskDetail(context.Background(), connect.NewRequest(&metricspb.GetDiskDetailRequest{Mount: "/data", VolumesOnly: true}))
	if err != nil {
		t.Fatal(err)
	}
	if req := mock.LastDiskDetailRequest(); !req.VolumesOnly || req.Mount != "/data" {
		t.Fatalf("inventory request did not reach monitor service: %+v", req)
	}
}

func TestGetDiskReadActivityReturnsBoundedCoverageAndRows(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().WithDiskReadActivity(procsampler.ReadActivity{
		Status: "partial", Platform: "linux", Matched: 2, PermissionDenied: 3, Semantics: "host-wide bounded process read sample",
		StorageRows: []procsampler.ReadActivityRow{{PID: 42, Name: "writer", Owner: "scenario-a", StorageBytesPerSecond: 2_000_000, ReturnedBytesPerSecond: 5_000_000}},
	})
	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/disk/read-activity", nil)
	handler.HandleGetDiskReadActivity(w, r)
	testutil.AssertStatusCode(t, w.Code, http.StatusOK)
	if !strings.Contains(w.Body.String(), `"status":"partial"`) || !strings.Contains(w.Body.String(), `"storage_bytes_per_second":2000000`) || !strings.Contains(w.Body.String(), `"permission_denied_observations":3`) {
		t.Fatalf("read activity response lost status, coverage, or rate: %s", w.Body.String())
	}
}

func TestGetNetworkDiagnosticRejectsUnboundedDuration(t *testing.T) {
	handler := NewMetricsHandler(&config.Config{}, handlermocks.NewMonitorQuerier(), slog.Default())
	_, err := handler.GetNetworkDiagnostic(context.Background(), connect.NewRequest(&metricspb.GetNetworkDiagnosticRequest{
		MaxDurationMs: 10001,
	}))
	if err == nil || connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("error = %v, want invalid argument", err)
	}
}

var _ MonitorQuerier = (*handlermocks.MonitorQuerier)(nil)

func TestFleetTimelineKeepsTypedEvidenceOnly(t *testing.T) {
	mock := handlermocks.NewMonitorQuerier().WithTimelineResponse(&models.MetricsTimelineResponse{
		WindowSeconds: 600, SampleIntervalSeconds: 30,
		Samples: []models.MetricTimelineSample{{CycleID: "sample-1", Timestamp: time.Now(), CPUUsage: 88, MemoryUsage: 94, TCPConnections: 321}},
	})
	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())
	w := httptest.NewRecorder()
	handler.HandleGetMetricsTimeline(w, httptest.NewRequest("GET", "/api/v1/metrics/timeline?view=fleet&window=600&interval=30", nil))
	body := testutil.DecodeJSONBody[map[string]any](t, w.Body.Bytes())
	sample := body["samples"].([]any)[0].(map[string]any)
	if len(sample) != 4 || sample["cycle_id"] != "sample-1" || sample["timestamp"] == nil || sample["cpu"] == nil || sample["memory"] == nil {
		t.Fatalf("unexpected fleet sample: %+v", sample)
	}
}

func TestTimelineChartPreservesTypedStateAndOnlyRequestedRates(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	measured := models.MetricState{CycleID: "cycle", Status: "measured", Units: "bytes/s", Value: 0, ObservedAt: now, Provenance: "source"}
	missing := models.MetricState{Status: "unsupported", Reason: "no receive counter"}
	mock := handlermocks.NewMonitorQuerier().WithTimelineResponse(&models.MetricsTimelineResponse{
		Samples: []models.MetricTimelineSample{{CycleID: "cycle", Timestamp: now, CPUState: measured,
			NetworkInterfaces: []models.NetworkInterface{{Name: "eth0", HardwareAddress: "private", ReceiveBytesPerSecond: missing, TransmitBytesPerSecond: measured}},
		}},
	})
	handler := NewMetricsHandler(&config.Config{}, mock, slog.Default())
	for _, view := range []string{"", "chart", "network"} {
		t.Run("view="+view, func(t *testing.T) {
			req := connect.NewRequest(&metricspb.GetMetricsTimelineRequest{ChartSummary: view != "", IncludeInterfaceRates: view == "network"})
			resp, err := handler.GetMetricsTimeline(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			sample := resp.Msg.Timeline.Samples[0]
			if _, ok := sample.Cpu.State.(*metricspb.MetricValue_Measured); !ok || sample.CycleId != "cycle" || !sample.Cpu.ObservedAt.AsTime().Equal(now) {
				t.Fatal("lost typed measured zero or observation time")
			}
			if view == "chart" {
				if len(sample.NetworkInterfaces) != 0 || sample.Cpu.CycleId != "" {
					t.Fatal("unexpected detail in chart")
				}
				return
			}
			nic := sample.NetworkInterfaces[0]
			if view == "" {
				if nic.HardwareAddress != "private" || nic.ReceivedBytes == nil || sample.Cpu.CycleId != "cycle" {
					t.Fatal("full view lost detail")
				}
				return
			}
			if nic.Name != "eth0" || nic.HardwareAddress != "" || nic.ReceivedBytes != nil || nic.ReceiveBytesPerSecond.GetUnsupportedReason() != missing.Reason || nic.TransmitBytesPerSecond.GetUnits() != "bytes/s" || nic.TransmitBytesPerSecond.GetCycleId() != "" {
				t.Fatalf("rates=%v", nic)
			}
		})
	}
}

func TestMachinesPreserveLocalWhenBridgeUnavailable(t *testing.T) {
	h := &MetricsHandler{bridge: nodereach.New(nodereach.Config{ResolveBridgeURL: func(context.Context) (string, error) { return "", fmt.Errorf("no bridge") }})}
	for _, path := range []string{"/api/v1/machines", "/api/v1/machines?view=fleet"} {
		w := httptest.NewRecorder()
		h.HandleGetMachines(w, httptest.NewRequest(http.MethodGet, path, nil))
		var rows []machineView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].ID != "" || !rows[0].Online || !rows[0].RemoteUnavailable || rows[0].Rental != nil {
			t.Fatalf("unexpected partial inventory %d %s", w.Code, w.Body.String())
		}
	}
}
