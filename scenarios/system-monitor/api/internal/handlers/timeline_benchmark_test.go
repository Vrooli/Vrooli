package handlers

import (
	"context"
	"database/sql"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/sqlite"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services"
	"google.golang.org/protobuf/proto"
)

// BenchmarkTimelineHistory measures a fixed local window from SQLite through
// Connect binary serialization. No collection, HTTP or remote calls run.
func BenchmarkTimelineHistory(b *testing.B) {
	path := os.Getenv("SYSTEM_MONITOR_BENCH_DB")
	if path == "" {
		b.Skip("set SYSTEM_MONITOR_BENCH_DB and SYSTEM_MONITOR_BENCH_END (RFC3339) for read-only history replay")
	}
	end, err := time.Parse(time.RFC3339, os.Getenv("SYSTEM_MONITOR_BENCH_END"))
	if err != nil {
		b.Fatal(err)
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	repo := sqlite.NewRepositoryFromDB(database.NewFromPrimary(db))
	cfg := &config.Config{}
	clock := services.NewStubClock(end)
	svc := services.NewMonitorService(cfg, repo, nil, services.WithMonitorClock(clock))
	handler := NewMetricsHandler(cfg, svc, slog.Default())
	for _, window := range []int32{3600, 86400} {
		for _, view := range []string{"full", "chart", "network", "fleet", "rolling", "rolling-full"} {
			b.Run((time.Duration(window)*time.Second).String()+"/"+view, func(b *testing.B) {
				req := connect.NewRequest(&metricspb.GetMetricsTimelineRequest{
					WindowSeconds:         &window,
					FleetSummary:          view == "fleet",
					ChartSummary:          view == "chart" || view == "network" || view == "rolling",
					IncludeInterfaceRates: view == "network",
				})
				clock.Advance(end.Sub(clock.Now()))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if view == "rolling" || view == "rolling-full" {
						clock.Advance(5 * time.Second)
					}
					resp, err := handler.GetMetricsTimeline(context.Background(), req)
					if err != nil {
						b.Fatal(err)
					}
					data, err := proto.Marshal(resp.Msg)
					if err != nil {
						b.Fatal(err)
					}
					n := len(resp.Msg.Timeline.Samples)
					if n == 0 {
						b.Fatal("empty benchmark history")
					}
					b.ReportMetric(float64(n), "cycles/op")
					b.ReportMetric(float64(len(data)), "wire-B/op")
				}
			})
		}
	}
}
