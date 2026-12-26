package handlers

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"google.golang.org/protobuf/proto"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	handlermocks "github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers/mocks"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/testutil"
)

func TestDiskReadActivityConnectPreservesPlatformUnsupported(t *testing.T) {
	handler := NewMetricsHandler(&config.Config{}, newMonitorQuerierWithDiskActivity(t), slog.Default())
	response, err := handler.GetDiskReadActivity(t.Context(), connect.NewRequest(&metricspb.GetDiskReadActivityRequest{}))
	if err != nil || response.Msg.GetActivity().GetStatus() != "unsupported" {
		t.Fatalf("activity=%+v err=%v", response.Msg, err)
	}
}

func TestDiskReadActivityRemoteRestPreservesNodeState(t *testing.T) {
	var gotPath string
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.ReadAll(r.Body)
		payload, _ := proto.Marshal(&metricspb.GetDiskReadActivityResponse{Activity: &metricspb.DiskReadActivity{
			Status: "unsupported", Reason: "per-process read activity has no native backend on this platform",
			Platform: "darwin", Semantics: "No read rates are inferred when the platform backend is unavailable.",
		}})
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(payload)
	}))
	defer bridge.Close()

	handler := &MetricsHandler{log: slog.Default(), bridge: nodereach.New(nodereach.Config{BridgeURL: bridge.URL})}
	rec := httptest.NewRecorder()
	handler.HandleGetDiskReadActivity(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/disk/read-activity?node=minimouse", nil))
	testutil.AssertStatusCode(t, rec.Code, http.StatusOK)
	if !strings.Contains(gotPath, "MetricsService/GetDiskReadActivity") {
		t.Fatalf("relay path = %q", gotPath)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"status":"unsupported"`) || !strings.Contains(body, `"platform":"darwin"`) {
		t.Fatalf("remote activity body = %s", body)
	}
}

func newMonitorQuerierWithDiskActivity(t *testing.T) MonitorQuerier {
	t.Helper()
	return handlermocks.NewMonitorQuerier().WithDiskReadActivity(procsampler.ReadActivity{
		Status: "unsupported", Platform: "darwin", Semantics: "unavailable",
	})
}
