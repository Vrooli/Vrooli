//go:build peer

package channelmanager

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"channel-manager/integrations/browser"
	core "channel-manager/internal/channelmanager"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/browserdeclaration"
	"github.com/vrooli/api-core/localhttp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
)

// Consume the actual owner response and then simulate an interrupted
// connection. Device Control has already committed and returned its run ID.
type dropExecutionAck struct {
	private http.RoundTripper
	writes  atomic.Int32
}

func (d *dropExecutionAck) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := d.private.RoundTrip(req)
	if !strings.HasSuffix(req.URL.Path, "/ExecuteWorkflow") {
		return res, err
	}
	d.writes.Add(1)
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return nil, errors.New("fixture lost the acknowledgement")
}

func TestPrivateDeviceControlHandoff(t *testing.T) {
	executable := os.Getenv("DEVICE_CONTROL_OWNER_BIN")
	if executable == "" {
		t.Skip("set DEVICE_CONTROL_OWNER_BIN to the private counted executor fixture")
	}
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var log bytes.Buffer
	child := exec.CommandContext(ctx, executable, "-test.run=^TestChannelManagerPrivateOwner$", "-test.v")
	child.Env = append(os.Environ(), "DEVICE_CONTROL_FIXTURE="+work)
	child.Stdout, child.Stderr = &log, &log
	require.NoError(t, child.Start())
	var stopped bool
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		_ = os.WriteFile(filepath.Join(work, "stop"), nil, 0600)
		if err := child.Wait(); err != nil {
			t.Errorf("Device Control: %v %s", err, log.String())
		}
	}
	defer stop()
	metadata := map[string]string{}
	require.Eventually(t, func() bool {
		raw, err := os.ReadFile(filepath.Join(work, "ready.json"))
		return err == nil && json.Unmarshal(raw, &metadata) == nil && metadata["namespace"] != ""
	}, 10*time.Second, 30*time.Millisecond)
	transport := &dropExecutionAck{private: localhttp.NewTransport(metadata["namespace"], false)}
	template, err := core.New([]core.Platform{{ID: "test", DailyCeiling: 2, ActionKinds: []string{"inspect"}, Formats: testFormats()}}, nil)
	require.NoError(t, err)
	template.SetBrowserProfileDeclarations(map[string]browserdeclaration.Profile{"operator-account": {Key: "operator-account", WorkflowRef: metadata["workflow_ref"]}})
	require.NoError(t, template.CreateIdentity(core.Identity{ID: "local", PlatformID: "test", Purpose: "brand", EnvironmentRef: "isolated", Status: "active", D009AcceptanceRef: "synthetic-fixture", AutomationMode: "operator-gated"}))
	action, err := template.Enqueue("local", "inspect", time.Now().Add(-time.Minute), 1, "private-fixture")
	require.NoError(t, err)
	var db *sql.DB
	var server *httptest.Server
	var client rpc.ChannelManagerServiceClient
	restart := func() {
		if server != nil {
			server.Close()
			require.NoError(t, db.Close())
		}
		db, err = sql.Open("sqlite", filepath.Join(work, "manager.db"))
		require.NoError(t, err)
		_, err = db.Exec(core.Schema())
		require.NoError(t, err)
		router := mux.NewRouter()
		moduleWithDependencies(template, core.NewStore(db), nil, browser.NewClientWithTransport(transport)).Mount(router)
		server = httptest.NewServer(browserOperatorFixture(router))
		client = rpc.NewChannelManagerServiceClient(server.Client(), server.URL)
	}
	restart()
	defer func() { server.Close(); _ = db.Close() }()
	_, err = client.AssignAutomation(ctx, connect.NewRequest(&pb.AssignAutomationRequest{IdentityId: "local", ConsumerProfileKey: "operator-account", SessionProfileRef: metadata["profile_id"], WorkflowRef: metadata["workflow_ref"], EnabledActionKinds: []string{"inspect"}}))
	require.NoError(t, err)
	dispatch := func() (*connect.Response[pb.DispatchBrowserActionResponse], error) {
		return client.DispatchBrowserAction(ctx, connect.NewRequest(&pb.DispatchBrowserActionRequest{ActionId: action.ID}))
	}
	lookup := func() (*connect.Response[pb.DispatchBrowserActionResponse], error) {
		return client.RecoverBrowserAction(ctx, connect.NewRequest(&pb.DispatchBrowserActionRequest{ActionId: action.ID}))
	}
	_, err = lookup()
	require.Error(t, err)
	require.EqualValues(t, 0, transport.writes.Load())
	_, err = dispatch()
	require.Error(t, err)
	require.EqualValues(t, 1, transport.writes.Load())
	restart()
	report, err := lookup()
	require.NoError(t, err)
	require.NotEmpty(t, report.Msg.ExecutionId)
	restart()
	replay, err := dispatch()
	require.NoError(t, err)
	require.Equal(t, report.Msg.ExecutionId, replay.Msg.ExecutionId)
	require.EqualValues(t, 1, transport.writes.Load())
	state, err := core.NewStore(db).Snapshot(ctx, template)
	require.NoError(t, err)
	require.Equal(t, core.Executing, state.Actions[action.ID].Status)
	require.Empty(t, state.Due("local"))
	require.Empty(t, state.Releases)
	stop()
	results, err := os.ReadFile(filepath.Join(work, "results.json"))
	require.NoError(t, err)
	require.JSONEq(t, `{"admissions":1,"runs":1}`, string(results))
	t.Log("Device Control executions via private socket, no write on preflight recovery, one acknowledgement dropped, two restarts, explicit recovery and replay. The original execution is known. External outcome remains unverified.", string(results))
}
