package session

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
	"google.golang.org/protobuf/proto"
)

func TestSimulationRequiresFreshAnonymousLease(t *testing.T) {
	for _, spec := range []Spec{
		{Mode: ModeExecution, ReuseMode: "reuse"},
		{Mode: ModeHybrid, ReuseMode: "fresh"},
		{Mode: ModeExecution, ReuseMode: "fresh", StorageState: json.RawMessage("{}")},
		{Mode: ModeExecution, ReuseMode: "fresh", BrowserBackend: "installed"},
		{Mode: ModeExecution, ReuseMode: "fresh", SessionProfileVersion: "stored"},
	} {
		spec.BrowserProfile = &persistence.BrowserProfile{Simulation: &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_OFFLINE}}
		_, err := (&Manager{}).Create(context.Background(), spec)
		require.ErrorContains(t, err, "fresh, anonymous")
		spec.BrowserProfile = nil
		spec.Journey = &contracts.JourneyCapture{Interactions: true, Checkpoints: []string{"open"}}
		_, err = (&Manager{}).Create(context.Background(), spec)
		require.ErrorContains(t, err, "fresh, anonymous")
	}
}

func TestSimulationOldOrMismatchedDriverClosesOnlyUnconfirmedLease(t *testing.T) {
	for _, tc := range []struct {
		name      string
		confirmed *base.BrowserSimulation
		reused    bool
	}{
		{"old", nil, false},
		{"missing observation", &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_OFFLINE}, false},
		{"wrong mode", &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_ONLINE}, false},
		{"reused", &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_OFFLINE}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			starts := make(chan driver.CreateSessionRequest, 1)
			closed := make(chan driver.CloseSessionRequest, 1)
			server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/session/start":
					var req driver.CreateSessionRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						http.Error(w, err.Error(), 400)
						return
					}
					starts <- req
					_ = json.NewEncoder(w).Encode(driver.CreateSessionResponse{SessionID: "sim", LeaseID: "exact", Simulation: tc.confirmed, Reused: tc.reused})
				case "/session/sim/close":
					var req driver.CloseSessionRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						http.Error(w, err.Error(), 400)
						return
					}
					closed <- req
					_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
				default:
					http.NotFound(w, r)
				}
			}))
			client, err := driver.NewClientWithURL(server.URL, driver.WithoutCircuitBreaker())
			require.NoError(t, err)
			manager := NewManagerWithClient(client)
			spec := Spec{Mode: ModeExecution, ExecutionID: uuid.New(), WorkflowID: uuid.New(), ReuseMode: "fresh",
				BrowserProfile: &persistence.BrowserProfile{Simulation: &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_OFFLINE}}}
			if tc.name == "missing observation" {
				spec.Journey = &contracts.JourneyCapture{Console: true, Network: true, Checkpoints: []string{"open"}}
			}
			_, err = manager.Create(context.Background(), spec)
			require.ErrorContains(t, err, "could not confirm")
			require.Len(t, starts, 1)
			request := <-starts
			require.Equal(t, "managed", request.Options.BrowserBackend)
			require.Equal(t, spec.Journey, request.Options.Journey)
			require.True(t, proto.Equal(spec.BrowserProfile.Simulation, request.Options.BrowserProfile.Simulation))
			require.Len(t, closed, 1)
			released := <-closed
			require.Equal(t, spec.ExecutionID.String(), released.ExecutionID)
			require.Equal(t, "exact", released.LeaseID)
			_, ok := manager.Get("sim")
			require.False(t, ok)
		})
	}
}
