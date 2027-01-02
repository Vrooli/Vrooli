// Command vega-snapshot exposes a single, read-only projection of Vega over MCP.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/mcpstdio"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
)

type object = map[string]any

func main() {
	server := mcpstdio.Server{
		Name: "vega-snapshot", Version: "1.0.0", MaxRequestBytes: 16 << 10, CallTimeout: 5 * time.Second,
		Tools: []object{{
			"name": "vega-snapshot", "description": "Read aggregate CPU, memory, disk and GPU usage on this computer from local Vega.",
			"inputSchema": object{"type": "object", "properties": object{}, "additionalProperties": false},
			"annotations": object{"readOnlyHint": true, "openWorldHint": false},
		}},
		Call: snapshot,
	}
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		os.Exit(1)
	}
}

func snapshot(ctx context.Context, call mcpstdio.Call) (object, error) {
	var args object
	if json.Unmarshal(call.Arguments, &args) != nil || args == nil || len(args) > 0 {
		return nil, errors.New("Vega snapshot takes no arguments.")
	}
	port, err := strconv.ParseUint(os.Getenv("VEGA_API_PORT"), 10, 16)
	if err != nil || port == 0 {
		return nil, errors.New("Set VEGA_API_PORT in your assistant to the local Vega API port.")
	}
	// The tool can never select a host, supply credentials, use a proxy or follow redirects.
	httpClient := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client := metricsconnect.NewMetricsServiceClient(httpClient, "http://127.0.0.1:"+strconv.FormatUint(port, 10), connect.WithReadMaxBytes(2<<20))
	result, err := client.GetCurrentMetrics(ctx, connect.NewRequest(&metrics.GetCurrentMetricsRequest{}))
	if err != nil || result.Msg.Metrics == nil {
		return nil, errors.New("Cannot read Vega. Check the local API port and personal local access.")
	}
	m := result.Msg.Metrics
	now := time.Now()
	data := object{"cpu": reading(m.Cpu, now), "memory": reading(m.Memory, now), "gpu": reading(m.Gpu, now), "disk": reading(m.Disk, now)}
	text, err := json.Marshal(data)
	if err != nil {
		return nil, errors.New("Invalid usage readings.")
	}
	return object{"content": []object{{"type": "text", "text": string(text)}}, "structuredContent": data}, nil
}

// Only emit known states, numbers and times. Diagnostic strings can contain
// private host details, and the legacy scalar fields conflate missing and zero.
func reading(value *metrics.MetricValue, now time.Time) object {
	result := object{"state": "unavailable"}
	switch v := value.GetState().(type) {
	case *metrics.MetricValue_FailedError:
		result["state"] = "failed"
	case *metrics.MetricValue_UnsupportedReason:
		result["state"] = "unsupported"
	case *metrics.MetricValue_StaleReason:
		result["state"] = "stale"
	case *metrics.MetricValue_NotYetSampledReason:
		result["state"] = "pending"
	case *metrics.MetricValue_Measured:
		if !value.ObservedAt.IsValid() || value.Units != "percent" || v.Measured < 0 || v.Measured > 100 || math.IsNaN(v.Measured) {
			return result
		}
		observed := value.ObservedAt.AsTime()
		result["observedAt"] = observed.UTC().Format(time.RFC3339Nano)
		budget := value.FreshnessBudgetSeconds
		if age := now.Sub(observed).Seconds(); age < 0 || !(budget > 0 && age <= budget && value.FreshnessSeconds <= budget) {
			result["state"] = "stale"
			return result
		}
		result["state"] = "measured"
		result["percent"] = math.Round(v.Measured*100) / 100
	}
	return result
}
