package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/mcpstdio"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type localMetrics struct {
	metricsconnect.UnimplementedMetricsServiceHandler
}

func (localMetrics) GetCurrentMetrics(_ context.Context, _ *connect.Request[metrics.GetCurrentMetricsRequest]) (*connect.Response[metrics.GetCurrentMetricsResponse], error) {
	return connect.NewResponse(&metrics.GetCurrentMetricsResponse{Metrics: &metrics.MetricsResponse{
		Cpu:     &metrics.MetricValue{State: &metrics.MetricValue_Measured{}, ObservedAt: timestamppb.Now(), Units: "percent", FreshnessBudgetSeconds: 30},
		Gpu:     &metrics.MetricValue{State: &metrics.MetricValue_FailedError{FailedError: "private diagnostic"}},
		Memory:  &metrics.MetricValue{State: &metrics.MetricValue_Measured{Measured: 80}, ObservedAt: timestamppb.New(time.Now().Add(-time.Hour)), Units: "percent", FreshnessBudgetSeconds: 30},
		CycleId: "private identity",
	}}), nil
}

func TestSnapshotSeparatesZeroMissingAndStaleAndHidesHostDetails(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(metricsconnect.NewMetricsServiceHandler(localMetrics{}))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv("VEGA_API_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
	invoke := func(args string) (object, error) {
		return snapshot(t.Context(), mcpstdio.Call{Arguments: json.RawMessage(args)})
	}
	if _, err := invoke(`{"host":"other"}`); err == nil {
		t.Fatal("model-supplied connection settings accepted")
	}
	out, err := invoke("{}")
	if err != nil {
		t.Fatal(err)
	}
	data := out["structuredContent"].(object)
	for name, want := range map[string]string{"cpu": "measured", "memory": "stale", "gpu": "failed", "disk": "unavailable"} {
		row := data[name].(object)
		if row["state"] != want {
			t.Fatalf("%s: %v", name, row)
		}
		v, measured := row["percent"]
		if measured != (name == "cpu") || measured && v != 0.0 {
			t.Fatalf("%s: %v", name, row)
		}
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "private") {
		t.Fatal("host detail leaked")
	}
	t.Setenv("VEGA_API_PORT", "127.0.0.1:8000")
	if _, err := invoke("{}"); err == nil {
		t.Fatal("invalid port accepted")
	}
}
