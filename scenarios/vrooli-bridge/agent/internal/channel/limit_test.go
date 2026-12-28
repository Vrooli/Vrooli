package channel

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/session"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

// longCommand runs until it is stopped, and says that it began.
type longCommand struct{ began chan string }

func (c longCommand) Run(ctx context.Context, argv []string, _ string, _ func(string)) (int, error) {
	c.began <- strings.Join(argv[1:], " ")
	<-ctx.Done()
	return 143, ctx.Err()
}

type runCollector struct {
	runs_v1connect.RunsServiceClient
	exits chan *sharedv1.RunEvent
}

func (c runCollector) ReportRunEvent(_ context.Context, req *connect.Request[runsv1.ReportRunEventRequest]) (*connect.Response[runsv1.ReportRunEventResponse], error) {
	if event := req.Msg.GetEvent(); event.GetKind() == sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT {
		c.exits <- event
	}
	return connect.NewResponse(&runsv1.ReportRunEventResponse{}), nil
}

func soon[T any](t *testing.T, from <-chan T, what string) T {
	t.Helper()
	select {
	case one := <-from:
		return one
	case <-time.After(10 * time.Second):
		t.Fatalf("no answer: %s", what)
		panic("unreachable")
	}
}

// One running agent. Joining is enough for everything, a limit set here counts at
// once also for what is running, every refusal is answered in words, and lifting
// the limit needs no restart.
func TestWhoeverThisComputerJoinedDoesEverythingUntilALimitIsSetHere(t *testing.T) {
	client, key := signedClient(t)
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	client.limit.StateDir, client.limit.Root = t.TempDir(), root
	client.cfg.NodeID, client.cfg.VrooliBin = "node-1", "vrooli"
	client.now, client.baseCtx = time.Now, t.Context()
	command := longCommand{began: make(chan string, 4)}
	client.commandRunner = command
	relays := newRelayCollector()
	client.relayReporter = relays
	runs := runCollector{exits: make(chan *sharedv1.RunEvent, 4)}
	client.runsRPC = runs
	replies := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 4)}
	client.scenarioRPC = replies
	calls := make(chan string, 4)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer app.Close()
	client.directHTTP = app.Client()
	client.resolveScenarioPortFunc = func(context.Context, string) (int, error) { return app.Listener.Addr().(*net.TCPAddr).Port, nil }

	send := func(id string, frame *channelv1.ServerFrame) {
		frame.FrameId = id
		client.handleServerFrame(signFrame(t, key, frame))
	}
	start := func(id string) {
		send(id+"-job", &channelv1.ServerFrame{Payload: &channelv1.ServerFrame_Job{Job: &channelv1.JobPush{RunId: id, Verb: "scenario start", Args: []string{"demo"}}}})
		send(id+"-relay", &channelv1.ServerFrame{Payload: &channelv1.ServerFrame_Relay{Relay: &channelv1.RelayRequest{CorrelationId: id, Scenario: "vrooli", Command: "scenario stop", Args: []string{"demo"}}}})
		send(id+"-call", &channelv1.ServerFrame{Payload: &channelv1.ServerFrame_ScenarioRequest{ScenarioRequest: &channelv1.ScenarioRequest{CorrelationId: id, Scenario: "vrooli-onboarding", Service: "vrooli.onboarding.v1.DemoService", Method: "Change"}}})
	}
	running := func() {
		soon(t, command.began, "the job")
		soon(t, command.began, "the relay")
		soon(t, calls, "the call")
	}
	ended := func(when string, kind sharedv1.RelayResponseKind) {
		exit := soon(t, runs.exits, when+", the job")
		require.NotZero(t, exit.GetExitCode(), when)
		require.True(t, strings.HasPrefix(waitRelayKind(t, relays.seen, kind).GetReason(), nodestate.LimitedHere), when)
		require.True(t, strings.HasPrefix(soon(t, replies.response, when+", the call").GetError(), nodestate.LimitedHere), when)
	}
	limited := func(level string) {
		require.NoError(t, nodestate.LimitAccess(client.limit.StateDir, level, "me", time.Now()))
	}
	go client.limit.Run(t.Context())

	start("joined")
	running()
	limited(nodestate.LevelLook)
	ended("stopped", sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_TERMINATED)
	start("limited")
	ended("refused", sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_FAILED)
	select {
	case line := <-command.began:
		t.Fatalf("it ran %q under the limit", line)
	default:
	}
	limited(nodestate.LevelFull)
	start("lifted")
	running()
	limited(nodestate.LevelOperate)
	select {
	case <-runs.exits:
		t.Fatal("a job that the limit allows was stopped")
	case <-time.After(3 * time.Second):
	}
	limited(nodestate.LevelLook)
	ended("stopped again", sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_TERMINATED)
}

// A terminal can do anything, so it ends with the first limit.
func TestALimitEndsATerminal(t *testing.T) {
	client, _ := signedClient(t)
	client.limit.StateDir, client.limit.Root = t.TempDir(), t.TempDir()
	client.now, client.baseCtx = time.Now, t.Context()
	frames := &sessionFrameCollector{closed: make(chan struct{})}
	client.rpc = frames
	client.openNodeSession("first", &sessionv1.Open{})
	require.Contains(t, client.sessions, "first")
	go client.limit.Run(t.Context())
	require.NoError(t, nodestate.LimitAccess(client.limit.StateDir, nodestate.LevelOperate, "me", time.Now()))
	soon(t, frames.closed, "the terminal goes on")
	require.Eventually(t, func() bool {
		client.mu.Lock()
		defer client.mu.Unlock()
		return len(client.sessions) == 0
	}, 5*time.Second, 10*time.Millisecond)

	client.openNodeSession("second", &sessionv1.Open{})
	client.mu.Lock()
	defer client.mu.Unlock()
	require.Empty(t, client.sessions)
	limited := 0
	for _, frame := range frames.snapshot() {
		if strings.HasPrefix(frame.GetClose().GetReason(), nodestate.LimitedHere) {
			limited++
		}
	}
	require.Equal(t, 2, limited, "both are told why")
}
