package exposure

import (
	"connectrpc.com/connect"
	"context"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	"testing"
	"time"
	"tunnel-manager/cli/internal/manifesttest"
)

type recorder struct {
	rpc.ExposureServiceClient
	expose *v1.ExposeRequest
	extend *v1.ExtendLeaseRequest
}

func (r *recorder) Expose(_ context.Context, req *connect.Request[v1.ExposeRequest]) (*connect.Response[v1.ExposeResponse], error) {
	r.expose = req.Msg
	return connect.NewResponse(&v1.ExposeResponse{}), nil
}
func (r *recorder) ExtendLease(_ context.Context, req *connect.Request[v1.ExtendLeaseRequest]) (*connect.Response[v1.ExtendLeaseResponse], error) {
	r.extend = req.Msg
	return connect.NewResponse(&v1.ExtendLeaseResponse{Lease: &v1.Lease{Id: req.Msg.LeaseId}}), nil
}
func (r *recorder) CheckLocalApp(_ context.Context, req *connect.Request[v1.CheckLocalAppRequest]) (*connect.Response[v1.CheckLocalAppResponse], error) {
	if req.Msg.Port != 9000 {
		return connect.NewResponse(&v1.CheckLocalAppResponse{}), nil
	}
	return connect.NewResponse(&v1.CheckLocalAppResponse{OwnerId: "listener", Status: 200}), nil
}
func TestGrantAndChangeTiming(t *testing.T) {
	r := &recorder{}
	h := handlers{client: r}
	local, err := h.localCall(manifesttest.Invocation(t, GroupName, "check-local", "9000"))
	require.NoError(t, err)
	_, err = h.exposeCall(manifesttest.Invocation(t, GroupName, "expose", "notes", "--until-stopped", "--local-owner-id", local.OwnerId))
	require.NoError(t, err)
	require.True(t, r.expose.UntilStopped)
	require.Equal(t, "listener", r.expose.LocalOwnerId)
	_, err = h.localCall(manifesttest.Invocation(t, GroupName, "check-local", "9001"))
	require.ErrorContains(t, err, "did not identify")
	require.Equal(t, "notes", r.expose.Scenario)
	require.Nil(t, r.expose.ExpiresAt)
	require.Zero(t, r.expose.TtlSeconds)
	end := time.Now().Add(time.Hour).Truncate(time.Second)
	_, err = h.extendCall(manifesttest.Invocation(t, GroupName, "extend", "lease", "--expires-at", end.Format(time.RFC3339)))
	require.NoError(t, err)
	require.True(t, r.extend.ExpiresAt.AsTime().Equal(end))
	require.Equal(t, "lease", r.extend.LeaseId)
	for _, args := range [][]string{{"--ttl", "30m"}, {"--ttl-seconds", "1800"}} {
		_, err = h.extendCall(manifesttest.Invocation(t, GroupName, "extend", append([]string{"lease"}, args...)...))
		require.NoError(t, err)
		require.EqualValues(t, 1800, r.extend.TtlSeconds)
	}
}
func TestRejectAmbiguousOrInvalidLifetimeBeforeCallingAPI(t *testing.T) {
	h := handlers{}
	for _, args := range [][]string{{"--ttl", "500ms"}, {"--ttl", "1h", "--until-stopped"}, {"--ttl", "1h", "--ttl-seconds", "600"}, {"--ttl-seconds", "0"}, {"--expires-at", "2020-01-01T00:00:00Z"}, {"--expires-at", "tomorrow"}} {
		_, err := h.exposeCall(manifesttest.Invocation(t, GroupName, "expose", append([]string{"notes"}, args...)...))
		require.Error(t, err)
	}
}
func TestClosingAndIndefinite(t *testing.T) {
	status, err := leaseStatusFlag("closing")
	require.NoError(t, err)
	require.Equal(t, v1.LeaseStatus_LEASE_STATUS_CLOSING, status)
	line := formatLease(&v1.Lease{Status: status, UntilStopped: true})
	require.Contains(t, line, "closing")
	require.Contains(t, line, "until stopped")
	require.NotContains(t, line, "expires")
}
