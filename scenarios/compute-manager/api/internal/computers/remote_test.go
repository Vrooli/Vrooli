package computers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	devicesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
)

// deviceStub is Device Control's device list, which records the identity it was
// asked with.
type deviceStub struct {
	devicesconnect.UnimplementedDeviceServiceHandler
	agentIdentity string
}

func (s *deviceStub) ListDevices(_ context.Context, req *connect.Request[devicesv1.ListDevicesRequest]) (*connect.Response[devicesv1.ListDevicesResponse], error) {
	s.agentIdentity = req.Header().Get(cliutil.HeaderAgentIdentityToken)
	return connect.NewResponse(&devicesv1.ListDevicesResponse{}), nil
}

// Device Control serves its device list to this machine's operator alone: a
// verified agent drives a device only through its own target grant, so it is
// refused the list. Compute Manager assembles that list for this machine, so it
// must ask as this machine, never forwarding the agent into a read an agent may
// not make. Without the fix the agent identity rides along and Device Control
// answers "did not accept your sign-in".
func TestScreensDoesNotForwardTheAgentIdentityToDeviceControl(t *testing.T) {
	stub := &deviceStub{}
	path, handler := devicesconnect.NewDeviceServiceHandler(stub)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	remote := &Remote{
		Resolve: func(context.Context, string) (string, error) { return server.URL, nil },
		Client:  &http.Client{Transport: provenance.ForwardingTransport{Base: http.DefaultTransport}},
	}

	// The inbound request is an agent run: proven, and carrying its identity.
	inbound := provenance.Middleware(provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run-a"}}, nil
	}))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !provenance.FromContext(r.Context()).IsVerifiedAgent() {
			t.Error("the fixture did not reach Device Control as a verified agent")
		}
		if _, err := remote.Screens(r.Context()); err != nil {
			t.Errorf("Screens: %v", err)
		}
	}))
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "run-a-credential")
	inbound.ServeHTTP(httptest.NewRecorder(), req)

	require.Empty(t, stub.agentIdentity, "Device Control saw the agent identity with the operator's device list")
}
