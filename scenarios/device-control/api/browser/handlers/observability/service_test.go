package observability

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	observabilityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/observability"
	observabilityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/observability/observabilityconnect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

func newClientForTest(t *testing.T, source http.HandlerFunc) observabilityconnect.ObservabilityServiceClient {
	t.Helper()
	var browser *driver.Client
	if source != nil {
		private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "command-channel", r.Header.Get("X-Device-Control-Driver"))
			assert.Empty(t, r.Header.Get("X-Playwright-Admin-Secret"))
			assert.Empty(t, r.Header.Get("Authorization"))
			source(w, r)
		}))
		t.Cleanup(private.Close)
		var err error
		browser, err = driver.NewClientWithURL(private.URL, driver.WithTransportKey("command-channel"))
		require.NoError(t, err)
		browser.SetAdministrativeSecret("private")
	}
	mount := Module(browser, nil)
	mux := http.NewServeMux()
	mux.Handle(mount.Path, mount.Handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return observabilityconnect.NewObservabilityServiceClient(server.Client(), server.URL)
}

func TestDiagnosticViewsUseProtectedCommandsOnly(t *testing.T) {
	client := newClientForTest(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"request": r.Method + " " + r.URL.RequestURI()})
	})
	status, err := client.GetObservability(t.Context(), connect.NewRequest(&observabilityv1.GetObservabilityRequest{Depth: "standard", NoCache: true}))
	require.NoError(t, err)
	require.Equal(t, "GET /observability?depth=standard&no_cache=true", status.Msg.Snapshot.AsMap()["request"])
	refresh, err := client.RefreshObservability(t.Context(), connect.NewRequest(&observabilityv1.RefreshObservabilityRequest{}))
	require.NoError(t, err)
	require.Equal(t, "POST /observability/refresh", refresh.Msg.Result.AsMap()["request"])
	list, err := client.GetSessionList(t.Context(), connect.NewRequest(&observabilityv1.GetSessionListRequest{}))
	require.NoError(t, err)
	require.Equal(t, "GET /observability/occupancy", list.Msg.Result.AsMap()["request"])
	metrics, err := client.GetMetrics(t.Context(), connect.NewRequest(&observabilityv1.GetMetricsRequest{}))
	require.NoError(t, err)
	require.Equal(t, "GET /observability/metrics", metrics.Msg.Result.AsMap()["request"])
	_, err = client.GetObservability(t.Context(), connect.NewRequest(&observabilityv1.GetObservabilityRequest{Depth: "../sessions"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestService_GetObservability_ProxyAndConnectPreserveRedactedCredential(t *testing.T) {
	for _, state := range []struct {
		name, currentValue string
		modified           bool
	}{
		{name: "unset"},
		{name: "set to default", currentValue: ""},
		{name: "modified", currentValue: "[REDACTED]", modified: true},
	} {
		for _, depth := range []string{"standard", "deep"} {
			t.Run(state.name+"/"+depth, func(t *testing.T) {
				option := map[string]any{
					"env_var": "PLAYWRIGHT_DRIVER_ADMIN_SECRET", "current_value": state.currentValue,
					"default_value": "", "is_modified": state.modified, "description": "recovery auth",
				}
				config := map[string]any{
					"summary": "configuration loaded", "modified_count": 0,
					"all_options": map[string]any{"internal": []any{option}},
				}
				if state.modified {
					config["modified_count"] = 1
					config["modified_options"] = []any{map[string]any{
						"env_var": "PLAYWRIGHT_DRIVER_ADMIN_SECRET", "current_value": state.currentValue, "default_value": "",
					}}
				}
				payload := map[string]any{"depth": depth, "config": config}
				body, err := json.Marshal(payload)
				require.NoError(t, err)
				client := newClientForTest(t, func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, "/observability", r.URL.Path)
					assert.Equal(t, depth, r.URL.Query().Get("depth"))
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(body)
				})
				resp, err := client.GetObservability(context.Background(), connect.NewRequest(&observabilityv1.GetObservabilityRequest{Depth: depth}))
				require.NoError(t, err)
				encoded, err := json.Marshal(resp.Msg.GetSnapshot().AsMap())
				require.NoError(t, err)
				assert.Contains(t, string(encoded), state.currentValue)
				assert.Equal(t, state.modified, resp.Msg.GetSnapshot().AsMap()["config"].(map[string]any)["modified_count"] == float64(1))
				assert.Contains(t, string(encoded), "configuration loaded")
			})
		}
	}
}

func TestUnavailableAndInvalidReportsKeepPrivateContentOffTheWire(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want connect.Code
	}{
		{"no driver", 0, "", connect.CodeUnavailable},
		{"unexpected upstream", 401, "private", connect.CodeUnavailable},
		{"upstream error", 500, "private", connect.CodeUnavailable},
		{"wrong shape", 200, "[123]", connect.CodeDataLoss},
		{"truncated", 200, "{\"private\":", connect.CodeDataLoss},
		{"oversize", 200, "{\"private\":\"" + strings.Repeat("x", 4<<20) + "\"}", connect.CodeDataLoss},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var source http.HandlerFunc
			if tc.code > 0 {
				source = func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tc.code)
					_, _ = w.Write([]byte(tc.body))
				}
			}
			_, err := newClientForTest(t, source).GetMetrics(t.Context(), connect.NewRequest(&observabilityv1.GetMetricsRequest{}))
			require.Error(t, err)
			require.Equal(t, tc.want, connect.CodeOf(err))
			require.NotContains(t, err.Error(), "private")
		})
	}
}

func TestService_ProxyDataRoutesShareErrorMapping(t *testing.T) {
	client := newClientForTest(t, http.NotFound)
	cases := []struct {
		name string
		call func() error
	}{
		{name: "snapshot", call: func() error {
			_, err := client.GetObservability(context.Background(), connect.NewRequest(&observabilityv1.GetObservabilityRequest{}))
			return err
		}},
		{name: "refresh", call: func() error {
			_, err := client.RefreshObservability(context.Background(), connect.NewRequest(&observabilityv1.RefreshObservabilityRequest{}))
			return err
		}},
		{name: "sessions", call: func() error {
			_, err := client.GetSessionList(context.Background(), connect.NewRequest(&observabilityv1.GetSessionListRequest{}))
			return err
		}},
		{name: "metrics", call: func() error {
			_, err := client.GetMetrics(context.Background(), connect.NewRequest(&observabilityv1.GetMetricsRequest{}))
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			require.Error(t, err)
			assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
		})
	}
}
