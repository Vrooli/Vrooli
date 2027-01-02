package deviceworkspace

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestDeviceWorkspaceActivityGateway(t *testing.T) {
	ctx := t.Context()
	service := control.New(registry.New(handoffAndroid{fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	owner := strings.Repeat("b", 64)
	target := service.ListDeviceTargets(ctx, owner)[0]
	binding := control.DeviceTargetRunBinding{Owner: owner, TargetID: target.ID, RunID: uuid.New(), GrantReceipt: "private", ExpiresAt: time.Now().Add(time.Minute)}
	agent, err := service.ShareDeviceTarget(ctx, binding, "", target.ControlID)
	require.NoError(t, err)
	var checks atomic.Int32
	verifier := workspaceVerifier(func(context.Context, string) (identity.Principal, error) {
		return identity.Principal{Subject: GatewayRole.Principal("another-scenario"), Kind: identity.ActorService, Verified: true,
			Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	module := ModuleWithRunStatus(service, verifier, func(_ context.Context, active control.DeviceTargetRunBinding) (bool, error) {
		checks.Add(1)
		return active == binding, nil
	}, NewViewers(service))
	path := Path + "/" + target.ID + "/activity"
	public := mux.NewRouter()
	module.Mount(public)
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set(OwnerHeader, owner)
	r.Header.Set("Authorization", "Bearer denied-source")
	w := httptest.NewRecorder()
	public.ServeHTTP(w, r)
	require.Equal(t, http.StatusForbidden, w.Code, "a different service cannot impersonate the private gateway")

	private := LocalGatewayHandler(module)
	for _, tc := range []struct {
		owner, suffix, extra string
		status               int
	}{
		{"", "", "", http.StatusBadRequest},
		{strings.Repeat("a", 64), "", "", http.StatusConflict},
		{owner, "?history=true", "", http.StatusBadRequest},
		{owner, "", OwnerHeader, http.StatusBadRequest},
		{owner, "", LeaseHeader, http.StatusBadRequest},
		{owner, "", ControlHeader, http.StatusBadRequest},
	} {
		r := httptest.NewRequest(http.MethodGet, path+tc.suffix, nil)
		r.Header.Set(OwnerHeader, tc.owner)
		if tc.extra != "" {
			r.Header.Add(tc.extra, uuid.NewString())
		}
		w := httptest.NewRecorder()
		private.ServeHTTP(w, r)
		require.Equal(t, tc.status, w.Code)
	}
	require.Zero(t, checks.Load())

	send := func(kind string) {
		t.Helper()
		require.NoError(t, service.InputDeviceTargetAgent(ctx, binding, agent.ControlID, control.DeviceTargetInput{Kind: kind}))
	}
	send("home") // No replay on connection.
	server := httptest.NewServer(private)
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
	require.NoError(t, err)
	req.Header.Set(OwnerHeader, owner)
	res, err := client.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Contains(t, res.Header.Get("Cache-Control"), "no-store")
	require.Equal(t, "application/x-ndjson", res.Header.Get("Content-Type"))
	reader := bufio.NewReader(res.Body)
	heartbeat, err := reader.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "\n", heartbeat)
	send("back")
	event, err := reader.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "{\"kind\":\"key\"}\n", event)
	_, err = service.TakeDeviceTarget(ctx, target.ID, owner, agent.ControlID)
	require.NoError(t, err)
	body, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Empty(t, body)
	require.EqualValues(t, 1, checks.Load())
}
