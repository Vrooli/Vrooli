package journeys

import (
	"connectrpc.com/connect"
	"context"
	"errors"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPDeviceClientWebViewUsesLeasedDeviceAndReturnsEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/devices/device-1/webview/attach", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"endpoint":{"attachment_id":"test-attachment","renderer_id":"renderer-1","renderer_url":"http://localhost:17827"}}`))
	}))
	defer server.Close()

	endpoint, err := (&HTTPDeviceClient{BaseURL: server.URL, Actor: "scenario-to-android"}).AttachWebView(context.Background(), Lease{DeviceID: "device-1", Token: "lease-token"}, "com.example.hello")
	require.NoError(t, err)
	require.Equal(t, WebViewAttachment{AttachmentID: "test-attachment", RendererID: "renderer-1", RendererURL: "http://localhost:17827"}, endpoint)
}

func TestHTTPDeviceClientWebViewRequiresDeviceIdentity(t *testing.T) {
	_, err := (&HTTPDeviceClient{BaseURL: "http://device-control"}).AttachWebView(context.Background(), Lease{Token: "lease-token"}, "com.example.hello")
	require.ErrorContains(t, err, "leased device identity")
}

func TestWebViewExecutionUsesOnlyTheOwnerAttachment(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios", "fixture", DefaultScenarioBASFlowPath)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(`{"nodes":[{"id":"wait","action":{"type":"ACTION_TYPE_WAIT","wait":{"selector":"body","state":"WAIT_STATE_VISIBLE"}}}]}`), 0600))
	got := make(chan *execution.ExecuteWorkflowOptions, 1)
	rpc := connect.NewUnaryHandler(api.WorkflowsServiceExecuteAdhocWorkflowProcedure, func(_ context.Context, r *connect.Request[execution.ExecuteAdhocRequest]) (*connect.Response[execution.ExecuteAdhocResponse], error) {
		got <- r.Msg.GetOptions()
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("fixture reached owner"))
	})
	server := httptest.NewServer(rpc)
	defer server.Close()
	client := HTTPBASClient{BaseURL: server.URL, FlowRoot: root, HTTP: server.Client()}
	request := BASRequest{Scenario: "fixture", RunID: "run", StepID: "check", IsolationLeaseID: "lease", Artifact: deliveryramp.Artifact{Checksum: "sha256:fixture"}, WebViewAttachment: WebViewAttachment{RendererID: "page", RendererURL: "https://fixture.test"}}
	_, err := client.Execute(t.Context(), request)
	require.ErrorContains(t, err, "leased attachment")
	request.AttachmentID = "attachment"
	_, err = client.Execute(t.Context(), request)
	require.ErrorContains(t, err, "fixture reached owner")
	options := <-got
	require.Empty(t, options.GetAppTarget().GetCdpEndpoint())
	require.Equal(t, "android-webview", options.GetAppTarget().GetTargetKind())
	require.Equal(t, "attachment", options.GetAppTarget().GetTargetId())
	require.Equal(t, "attachment", options.GetValidationContext().GetTargetId())
	require.Equal(t, "lease", options.GetValidationContext().GetIsolationLeaseId())
}
