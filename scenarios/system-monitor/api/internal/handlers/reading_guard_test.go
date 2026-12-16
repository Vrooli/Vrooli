package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	metrics "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	mc "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
	registry "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	rc "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
)

func TestComparisonBindingKeepsLegacyGenerationZeroSelectable(t *testing.T) {
	node := &registry.Node{Id: "legacy", RegistryRecordPresent: true, HeartbeatFresh: true, Dispatchable: true, EnrollmentGeneration: 0, OwnerRevision: 4, Scopes: []string{"system-monitor:read", "vrooli-bridge:read"}}
	if got := comparisonBinding(node); got != "legacy/0/4" {
		t.Fatalf("legacy binding = %q", got)
	}
	node.OwnerRevision = 5
	if got := comparisonBinding(node); got != "legacy/0/5" {
		t.Fatalf("owner revision change must change the binding: %q", got)
	}
	node.EnrollmentGeneration = -1
	if got := comparisonBinding(node); got != "" {
		t.Fatalf("negative generation must be refused: %q", got)
	}
}

func TestRemoteReadPinnedAcrossBridgeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, query     string
		relink, allowed bool
		calls           int32
	}{
		{"stable", "&binding=mini%2F2%2F3", false, true, 1},
		{"legacy", "&binding=mini%2F0%2F3", false, true, 1},
		{"old", "&binding=mini/1/3", false, false, 0},
		{"missing value", "&binding=", false, false, 0},
		{"ambiguous", "&binding=mini/2/3&binding=mini/2/3", false, false, 0},
		{"replaced in flight", "&binding=mini/2/3", true, false, 1},
		{"direct by id", "", false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			var calls atomic.Int32
			mux.Handle(rc.NodeRegistryServiceGetNodeProcedure, connect.NewUnaryHandler(rc.NodeRegistryServiceGetNodeProcedure, func(_ context.Context, req *connect.Request[registry.GetNodeRequest]) (*connect.Response[registry.GetNodeResponse], error) {
				if req.Msg.Id != "mini" {
					t.Errorf("unexpected id %q", req.Msg.Id)
				}
				generation := int64(2)
				if tc.name == "legacy" {
					generation = 0
				}
				node := &registry.Node{Id: "mini", RegistryRecordPresent: true, HeartbeatFresh: true, Dispatchable: true, EnrollmentGeneration: generation, OwnerRevision: 3, Scopes: []string{"system-monitor:read", "vrooli-bridge:read"}}
				if tc.relink && calls.Load() > 0 {
					node.EnrollmentGeneration++
				}
				return connect.NewResponse(&registry.GetNodeResponse{Node: node}), nil
			}))
			mux.Handle("/api/v1/targets/mini/scenarios/system-monitor"+mc.MetricsServiceGetCurrentMetricsProcedure, connect.NewUnaryHandler(mc.MetricsServiceGetCurrentMetricsProcedure, func(_ context.Context, req *connect.Request[metrics.GetCurrentMetricsRequest]) (*connect.Response[metrics.GetCurrentMetricsResponse], error) {
				calls.Add(1)
				return connect.NewResponse(&metrics.GetCurrentMetricsResponse{Metrics: &metrics.MetricsResponse{CycleId: "private-sample"}}), nil
			}))
			server := httptest.NewServer(mux)
			defer server.Close()
			h := MetricsHandler{log: slog.Default(), bridge: nodereach.New(nodereach.Config{BridgeURL: server.URL, Token: "fixture"})}
			w := httptest.NewRecorder()
			h.HandleGetCurrentMetrics(w, httptest.NewRequest("GET", "/metrics/current?node=mini"+tc.query, nil))
			if (w.Code == 200) != tc.allowed || strings.Contains(w.Body.String(), "private-sample") != tc.allowed || calls.Load() != tc.calls {
				t.Fatalf("status %d body %s dispatches %d", w.Code, w.Body.String(), calls.Load())
			}
		})
	}
}
