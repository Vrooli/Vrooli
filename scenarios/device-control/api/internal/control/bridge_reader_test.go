package control

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	attachedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/attached_devices"
	attachedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/attached_devices/attached_devices_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type bridgeHTTPClientFunc func(*http.Request) (*http.Response, error)

func (f bridgeHTTPClientFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

func TestOwnerSessionHTTPClientAddsBearerAndRetriesOnceAfterUnauthorized(t *testing.T) {
	requests := 0
	client := &ownerSessionHTTPClient{base: bridgeHTTPClientFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		require.Equal(t, "Bearer owner-session-token", req.Header.Get("Authorization"))
		status := http.StatusUnauthorized
		if requests == 2 {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(nil)), Header: make(http.Header)}, nil
	}), resolveCredential: func(context.Context) (string, string, error) {
		return "Bearer", "owner-session-token", nil
	}}
	req, err := http.NewRequest(http.MethodPost, "http://bridge.test/ListAttachedDevices", bytes.NewBufferString("{}"))
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, 2, requests)
}

func TestOwnerSessionHTTPClientPreservesLocalSessionScheme(t *testing.T) {
	requests := 0
	client := &ownerSessionHTTPClient{
		base: bridgeHTTPClientFunc(func(req *http.Request) (*http.Response, error) {
			requests++
			require.Equal(t, "LocalSession OS1.session", req.Header.Get("Authorization"))
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(nil)), Header: make(http.Header)}, nil
		}),
		resolveCredential: func(context.Context) (string, string, error) {
			return "LocalSession", "OS1.session", nil
		},
	}
	req, err := http.NewRequest(http.MethodGet, "http://bridge.test/ListAttachedDevices", nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, 1, requests)
}

func TestOwnerTokenFileRejectsGroupReadableCredentials(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "owner-token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("owner-session-token"), 0o600))
	// A restrictive process umask must not turn the refusal case into a valid file.
	require.NoError(t, os.Chmod(tokenPath, 0o640))

	_, err := readOwnerTokenFile(BridgeCredentialConfig{OwnerTokenFile: tokenPath})
	require.ErrorContains(t, err, "must be owner-only")
}

func TestOwnerTokenFileUsesInjectedConfigAndFallback(t *testing.T) {
	dir := t.TempDir()
	bridgePath := filepath.Join(dir, "bridge-token")
	authPath := filepath.Join(dir, "auth-token")
	require.NoError(t, os.WriteFile(bridgePath, []byte("bridge-token"), 0o600))
	require.NoError(t, os.WriteFile(authPath, []byte("auth-token"), 0o600))

	token, err := readOwnerTokenFile(BridgeCredentialConfig{OwnerTokenFile: bridgePath, AuthTokenFile: authPath})
	require.NoError(t, err)
	require.Equal(t, "bridge-token", token, "the Bridge-specific path takes precedence")

	token, err = readOwnerTokenFile(BridgeCredentialConfig{AuthTokenFile: authPath})
	require.NoError(t, err)
	require.Equal(t, "auth-token", token, "the authenticator path remains a fallback")
}

type bridgeGetHandler struct {
	attachedconnect.UnimplementedAttachedDeviceServiceHandler
	device    *attachedv1.AttachedDevice
	requested []string
}

func (h *bridgeGetHandler) GetAttachedDevice(_ context.Context, req *connect.Request[attachedv1.GetAttachedDeviceRequest]) (*connect.Response[attachedv1.AttachedDeviceResponse], error) {
	h.requested = append(h.requested, req.Msg.Id)
	return connect.NewResponse(&attachedv1.AttachedDeviceResponse{Device: h.device}), nil
}

func TestBridgeExactLookupOverConnect(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	a := remote.device
	handler := &bridgeGetHandler{device: &attachedv1.AttachedDevice{Id: a.ID, Kind: a.Kind, HostNodeId: a.HostNodeID, Serial: a.Serial, Reachability: a.Reachability, TrustState: a.TrustState}}
	_, mux := attachedconnect.NewAttachedDeviceServiceHandler(handler)
	// Exercise the actual Connect client and wire contract in memory. Do not
	// read credentials, resolve a scenario or open a listening port.
	svc.attached = &lazyBridgeAttachedReader{
		resolveURL: func(context.Context, string) (string, error) { return "http://bridge.test", nil },
		httpClient: bridgeHTTPClientFunc(func(req *http.Request) (*http.Response, error) {
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, req)
			return recorder.Result(), nil
		}),
	}
	lease, err := svc.Acquire(localUSB, "owner", 0)
	require.NoError(t, err)
	act := func() error {
		_, err := svc.ActuateDevice(ctx, localUSB, "owner", lease.LeaseToken, DirectActuation{Key: "HOME"})
		return err
	}
	require.NoError(t, act())
	handler.device.RevokedAt = timestamppb.Now()
	require.Error(t, act())
	handler.device = nil
	require.Error(t, act())
	require.Equal(t, []string{a.ID, a.ID, a.ID}, handler.requested)
	require.Len(t, phone.Calls(), 1)
}
