package channel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/platform-go/managedservice"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/nodecred"
)

type hostFunc func(*companionv1.CompanionCommand) *companionv1.CompanionResponse

func (f hostFunc) Handle(_ context.Context, c *companionv1.CompanionCommand) *companionv1.CompanionResponse {
	return f(c)
}
func (hostFunc) Observations(time.Time) []capabilityprobe.Observation { return nil }

func watcherCall(method, path string) *channelv1.ScenarioRequest {
	row, _ := managedservice.Get(managedservice.ComputeWatcher)
	return &channelv1.ScenarioRequest{CorrelationId: "c", Scenario: row.Scenario, Service: row.RPCService, Method: method, HttpPath: path, Request: []byte("list"), MaxResponseBytes: 256}
}

func TestCallsForAListedProgramReachOnlyItsSocket(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	row, _ := managedservice.Get(managedservice.ComputeWatcher)
	listener, err := localhttp.Listen(row.Socket)
	if err != nil {
		t.Skipf("no owner-only socket here: %v", err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("answer " + r.URL.Path)) })}
	go func() { _ = localhttp.Serve(server, listener) }()
	t.Cleanup(func() { _ = server.Close() })

	collector := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 1)}
	client := NewClient(config.Config{NodeID: "attic"}, WithScenarioResponseReporter(collector), WithScenarioPortResolver(func(context.Context, string) (int, error) {
		t.Error("the call fell through to a scenario")
		return 0, context.Canceled
	}))
	client.runScenarioRequest(watcherCall("Exchange", ""))
	got := <-collector.response
	require.Empty(t, got.GetError())
	require.Equal(t, "answer /"+row.RPCService+"/Exchange", string(got.GetResponse()))
	for _, bad := range []*channelv1.ScenarioRequest{watcherCall("Reset", ""), watcherCall("Exchange", "/anything")} {
		client.runScenarioRequest(bad)
		require.NotEmpty(t, (<-collector.response).GetError())
	}
}

type programServer struct {
	*fakeControlPlane
	node, sig string
	reported  chan *companionv1.CompanionResponse
}

func (p *programServer) ReadServiceBinary(_ context.Context, r *connect.Request[presencev1.ReadServiceBinaryRequest]) (*connect.Response[presencev1.ReadServiceBinaryResponse], error) {
	p.node, p.sig = r.Header().Get("X-Bridge-Node"), r.Header().Get("X-Bridge-Sig")
	return connect.NewResponse(&presencev1.ReadServiceBinaryResponse{Data: []byte(r.Msg.GetOperationId())}), nil
}

func (p *programServer) ReportCompanionResponse(_ context.Context, r *connect.Request[presencev1.ReportCompanionResponseRequest]) (*connect.Response[presencev1.ReportCompanionResponseResponse], error) {
	p.reported <- r.Msg.GetResponse()
	return connect.NewResponse(&presencev1.ReportCompanionResponseResponse{Accepted: true}), nil
}

func TestAServiceCommandIsHandledAndReportedUnderItsOwnName(t *testing.T) {
	plane := &programServer{fakeControlPlane: newFakeControlPlane(), reported: make(chan *companionv1.CompanionResponse, 1)}
	path, handler := presence_v1connect.NewPresenceServiceHandler(plane)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	cred, err := nodecred.LoadOrCreate(filepath.Join(t.TempDir(), "node.key"))
	require.NoError(t, err)

	var client *Client
	client = NewClient(config.Config{NodeID: "attic", ControlPlaneURL: server.URL}, WithCredential(cred), WithServices(hostFunc(func(c *companionv1.CompanionCommand) *companionv1.CompanionResponse {
		part, err := client.ReadServiceBinary(context.Background(), c.GetOperationId(), 0)
		require.NoError(t, err)
		return &companionv1.CompanionResponse{Version: string(part), State: companionv1.CompanionState_COMPANION_STATE_READY}
	})))
	command := &companionv1.CompanionCommand{OperationId: "op-1", NodeId: "attic", ServiceId: managedservice.ComputeWatcher, Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL}
	client.handleServiceCommand(command)
	got := <-plane.reported
	require.Equal(t, "op-1", got.GetVersion())
	require.Equal(t, managedservice.ComputeWatcher, got.GetServiceId())
	require.Equal(t, "attic", plane.node)
	require.NotEmpty(t, plane.sig)

	command.NodeId = "someone-else"
	client.handleServiceCommand(command)
	require.Empty(t, plane.reported)
}
