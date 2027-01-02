// Loaded into Device Control's deviceworkspace package by replay.py.
package deviceworkspace

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// Match the provider fixture's target ID without touching any real devices.
type atlasAndroid struct {
	handoffAndroid
	target string
}

func (a atlasAndroid) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	devices, err := a.handoffAndroid.Enumerate(ctx)
	devices[0].ID = a.target
	return devices, err
}

func atlasShare(t *testing.T, current deviceTargetDecision, body json.RawMessage) (*control.Service, int) {
	t.Helper()
	fake := handoffAndroid{fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}
	service := control.New(strategyregistry.New(atlasAndroid{fake, current.TargetID}))
	t.Cleanup(func() { require.NoError(t, service.QuiesceObservers(context.Background())) })
	devices := service.ListDeviceTargets(t.Context(), current.OwnerKey)
	require.Len(t, devices, 1)
	require.Equal(t, current.TargetID, devices[0].ID)
	payload, err := json.Marshal(map[string]any{"control_id": devices[0].ControlID, "decision": body})
	require.NoError(t, err)
	req := httptest.NewRequest("POST", Path+"/"+current.TargetID+"/share", bytes.NewReader(payload))
	req.Header.Set(OwnerHeader, current.OwnerKey)
	result := httptest.NewRecorder()
	LocalGatewayHandler(Module(service, nil)).ServeHTTP(result, req)
	require.NotContains(t, result.Body.String(), current.GrantReceipt)
	return service, result.Code
}

func TestAtlasHandoff(t *testing.T) {
	var cases map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(os.Getenv("ATLAS_CASES")), &cases))
	var current deviceTargetDecision
	require.NoError(t, json.Unmarshal(cases["current"], &current))
	for name, body := range cases {
		// The current Web Console relay sends exactly the original five fields.
		// Use that decision to establish a turn, then vary the direct verification.
		target, shared := atlasShare(t, current, cases["current"])
		require.Equal(t, http.StatusOK, shared)
		// A separate fresh service asks what would happen if the relay copied all fields.
		_, allFields := atlasShare(t, current, body)
		calls := 0
		authority := &agentManagerAuthority{
			resolve: func(context.Context) (string, error) { return "https://authority.invalid", nil },
			client: &http.Client{Transport: statusRoundTripper(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "POST", r.Method)
				require.Equal(t, "/api/v1/device/targets/authorize", r.URL.Path)
				require.Equal(t, current.GrantReceipt, r.Header.Get(deviceGrantHeader))
				var selection map[string]string
				require.NoError(t, json.NewDecoder(r.Body).Decode(&selection))
				require.Equal(t, map[string]string{"target_id": current.TargetID}, selection)
				w := httptest.NewRecorder()
				_, _ = w.Write(body)
				return w.Result(), nil
			})},
		}
		router := mux.NewRouter()
		AgentModule(target, authority).Mount(router)
		req := httptest.NewRequest("POST", Path+"/"+current.TargetID+"/agent/attach", nil)
		req.Header.Set(cliutil.HeaderAgentIdentityToken, "fixture")
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		require.Equal(t, 1, calls)
		require.NotContains(t, result.Body.String(), current.GrantReceipt)
		var reply struct{ Code string }
		require.NoError(t, json.Unmarshal(result.Body.Bytes(), &reply))
		summary, err := json.Marshal(map[string]any{"case": name, "status": result.Code,
			"error": reply.Code, "initial_share": shared, "if_relay_copied_all_fields": allFields})
		require.NoError(t, err)
		t.Logf("ATLAS %s", summary)
	}
}
