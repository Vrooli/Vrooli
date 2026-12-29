package nodereach

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"connectrpc.com/connect"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	relayv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay"
	relayconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay/relayv1connect"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/session"
	"google.golang.org/protobuf/proto"
)

func TestCallRequestPreservesTypedArguments(t *testing.T) {
	// The public request shape itself is the fidelity contract. The transport
	// test below verifies the protobuf projection with a local Connect server in
	// the package's integration suite; this assertion prevents future CSV APIs.
	req := CallRequest{NodeID: "node", Scenario: "demo", Command: "run", Args: []string{"a,b", ""}}
	if len(req.Args) != 2 || req.Args[0] != "a,b" || req.Args[1] != "" {
		t.Fatalf("typed args changed: %#v", req.Args)
	}
}

func TestEndpointUsesResolverAndTimeoutIsExplicit(t *testing.T) {
	called := false
	c := New(Config{HTTPClient: &http.Client{}, ResolveBridgeURL: func(context.Context) (string, error) {
		called = true
		return "http://bridge.test/", nil
	}})
	if _, err := c.endpoint(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("Bridge resolver was not called")
	}
	if got := seconds(1500 * time.Millisecond); got != 2 {
		t.Fatalf("seconds = %d, want 2", got)
	}
}

func TestMissingNodeIsTyped(t *testing.T) {
	c := New(Config{})
	_, err := c.Call(context.Background(), CallRequest{Command: "status"})
	if !IsKind(err, ErrNodeNotFound) {
		t.Fatalf("error = %v, want typed node-not-found", err)
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Node == "" && typed.Verb == "" {
		t.Fatalf("typed details missing: %#v", typed)
	}
}

func TestDispatchRefusesIncompleteRequestBeforeBridge(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client := New(Config{BridgeURL: server.URL, Token: "owner"})

	cases := []struct {
		name string
		req  DispatchRequest
	}{
		{"missing node", DispatchRequest{Scenario: "web-search", Verb: "scenario test"}},
		{"missing target scenario", DispatchRequest{NodeID: "node-1", Verb: "scenario test"}},
		{"missing operation", DispatchRequest{NodeID: "node-1", Scenario: "web-search"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.Dispatch(context.Background(), tc.req)
			if !IsKind(err, ErrInvalidRequest) {
				t.Fatalf("Dispatch error = %v, want typed invalid request", err)
			}
		})
	}
	if requests != 0 {
		t.Fatalf("invalid requests reached Bridge %d times", requests)
	}
}

func TestDispatchCarriesIdempotencyKeyAndReplayReceipt(t *testing.T) {
	var received *dispatchv1.DispatchJobRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			return
		}
		received = &dispatchv1.DispatchJobRequest{}
		if err := proto.Unmarshal(body, received); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		response, err := proto.Marshal(&dispatchv1.DispatchJobResponse{RunId: "durable-1", Replayed: true})
		if err != nil {
			t.Errorf("encode response: %v", err)
			return
		}
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(response)
	}))
	defer server.Close()

	client := New(Config{BridgeURL: server.URL, Token: "owner"})
	response, err := client.Dispatch(context.Background(), DispatchRequest{NodeID: "node-1", Scenario: "second-scenario", Verb: "scenario test", DeploymentTier: "vps", RequestID: "request-1"})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if received == nil || received.GetRequestId() != "request-1" || received.GetScenario() != "second-scenario" || received.GetDeploymentTier() != "vps" {
		t.Fatalf("typed request = %+v", received)
	}
	if response.RunID != "durable-1" || !response.Replayed {
		t.Fatalf("dispatch receipt = %+v", response)
	}
}

func TestDispatchRefusalClassificationKeepsAmbiguousErrorsRetryable(t *testing.T) {
	if !IsPreEffectDispatchRefusal(connect.NewError(connect.CodeFailedPrecondition, errors.New("tier mismatch"))) {
		t.Fatal("failed-precondition must be recognized as a pre-effect Bridge refusal")
	}
	if IsPreEffectDispatchRefusal(connect.NewError(connect.CodeUnavailable, errors.New("connection lost"))) {
		t.Fatal("unavailable response must remain ambiguous for same-key retry")
	}
}

func TestCallScenarioUsesBoundedTargetProcedure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/targets/node-1/scenarios/system-monitor/system_monitor.MetricsService/GetCurrentMetrics" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Content-Type") != "application/proto" {
			t.Fatalf("content type = %q", r.Header.Get("Content-Type"))
		}
		_, _ = w.Write([]byte("response"))
	}))
	defer server.Close()
	client := New(Config{BridgeURL: server.URL, Token: "owner"})
	body, err := client.CallScenario(context.Background(), ScenarioRequest{NodeID: "node-1", Scenario: "system-monitor", Procedure: "/system_monitor.MetricsService/GetCurrentMetrics", Body: []byte("request"), Timeout: time.Second, MaxResponse: 64})
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "response" {
		t.Fatalf("body = %q", body)
	}
}

func TestCallScenarioCarriesNonPostHTTPMethod(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("proxy method = %q, want POST", r.Method)
		}
		if r.Header.Get("X-Vrooli-HTTP-Method") != http.MethodGet {
			t.Fatalf("forwarded method = %q, want GET", r.Header.Get("X-Vrooli-HTTP-Method"))
		}
		_, _ = w.Write([]byte("response"))
	}))
	defer server.Close()
	client := New(Config{BridgeURL: server.URL, Token: "owner"})
	if _, err := client.CallScenario(context.Background(), ScenarioRequest{NodeID: "node-1", Scenario: "vrooli-onboarding", RESTPath: "api/v2/readiness", HTTPMethod: http.MethodGet, Timeout: time.Second}); err != nil {
		t.Fatal(err)
	}
}

func TestOpenReturnsTypedTransportFailure(t *testing.T) {
	c := New(Config{ResolveBridgeURL: func(context.Context) (string, error) {
		return "http://127.0.0.1:1", nil
	}})
	_, err := c.Open(context.Background(), OpenRequest{NodeID: "n", Command: "shell"}, time.Second)
	if !IsKind(err, ErrTransport) {
		t.Fatalf("Open error = %v, want typed transport failure", err)
	}
}

func TestOpenClassifiesHandshakeRejectionAndKeepsBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "node lacks required transport scope vrooli-bridge:write", http.StatusForbidden)
	}))
	defer server.Close()

	client := New(Config{BridgeURL: server.URL})
	_, err := client.Open(context.Background(), OpenRequest{NodeID: "node-1", Command: "shell"}, time.Second)
	if !IsKind(err, ErrMissingScope) {
		t.Fatalf("Open error = %v, want missing-scope classification", err)
	}
	if !strings.Contains(err.Error(), "vrooli-bridge:write") {
		t.Fatalf("Open error = %v, want server rejection body", err)
	}
}

func TestOpenClassifiesHandshakeHTTPStatuses(t *testing.T) {
	// Bridge answers 401 when it cannot authenticate the caller at all, and
	// 403 both for a missing grant and for a missing second factor; only the
	// body tells the two 403s apart.
	for _, tc := range []struct {
		name   string
		status int
		body   string
		kind   ErrorKind
	}{
		{"unauthenticated", http.StatusUnauthorized, "owner authentication required", ErrUnauthenticated},
		{"missing grant", http.StatusForbidden, "owner authorization ceiling does not include vrooli-bridge:write", ErrMissingScope},
		{"missing reauth", http.StatusForbidden, "owner re-authentication required", ErrMissingReauth},
		{"rejected reauth", http.StatusForbidden, "owner re-authentication rejected", ErrMissingReauth},
		{"not found", http.StatusNotFound, "node not found", ErrNodeNotFound},
		{"unavailable", http.StatusServiceUnavailable, "node offline", ErrNodeUnavailable},
		{"bad request", http.StatusBadRequest, "handshake diagnostic", ErrTransport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, tc.body, tc.status)
			}))
			defer server.Close()

			client := New(Config{BridgeURL: server.URL})
			_, err := client.Open(context.Background(), OpenRequest{NodeID: "node-1"}, time.Second)
			if !IsKind(err, tc.kind) {
				t.Fatalf("status %d (%q) classified as %v, want %v", tc.status, tc.body, err, tc.kind)
			}
			if !strings.Contains(err.Error(), tc.body) {
				t.Fatalf("status %d error = %v, want response body", tc.status, err)
			}
		})
	}
}

func TestSessionReadReturnsBridgeCloseReason(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		open, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Open{Open: &sessionv1.Open{SessionId: "s1"}}})
		closeFrame, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Reason: "shell_not_allowed"}}})
		_ = conn.WriteMessage(websocket.BinaryMessage, open)
		_ = conn.WriteMessage(websocket.BinaryMessage, closeFrame)
		select {}
	}))
	defer server.Close()

	client := New(Config{BridgeURL: server.URL})
	sess, err := client.Open(context.Background(), OpenRequest{NodeID: "node-1"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	buf := make([]byte, 1)
	_, err = sess.Read(buf)
	if err == nil || !strings.Contains(err.Error(), "shell_not_allowed") {
		t.Fatalf("Read error = %v, want close reason", err)
	}
	status, ok := sess.TerminalStatus()
	if !ok || status.Code != "closed" || status.Reason != "shell_not_allowed" {
		t.Fatalf("TerminalStatus() = (%+v, %t), want close reason", status, ok)
	}
}

func TestSessionReconnectsAndPreservesSessionID(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		if got := r.URL.Query().Get("session_id"); got != "session-1" {
			t.Errorf("session_id = %q, want session-1", got)
		}
		open, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Open{Open: &sessionv1.Open{SessionId: "session-1"}}})
		if err := conn.WriteMessage(websocket.BinaryMessage, open); err != nil {
			t.Errorf("write open: %v", err)
			return
		}
		if connections.Add(1) == 1 {
			time.Sleep(50 * time.Millisecond)
			return
		}
		data, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Data{Data: &sessionv1.Data{Data: []byte("reconnected")}}})
		_ = conn.WriteMessage(websocket.BinaryMessage, data)
		select {}
	}))
	defer server.Close()

	client := New(Config{BridgeURL: server.URL})
	sess, err := client.Open(context.Background(), OpenRequest{NodeID: "node-1", SessionID: "session-1"}, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	buf := make([]byte, len("reconnected"))
	if _, err := io.ReadFull(sess, buf); err != nil {
		t.Fatalf("read after reconnect: %v", err)
	}
	if string(buf) != "reconnected" {
		t.Fatalf("read after reconnect = %q", buf)
	}
}

// TestSessionReconnectMintsAFreshCredential pins the reconnect contract for
// short-lived owner sessions: a reconnect must present a newly resolved
// credential. Replaying the header captured at Open made every reconnect
// after the 15-minute LocalSession lifetime fail with 401.
func TestSessionReconnectMintsAFreshCredential(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var connections atomic.Int32
	headers := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers <- r.Header.Get("Authorization")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		open, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Open{Open: &sessionv1.Open{SessionId: "session-1"}}})
		if err := conn.WriteMessage(websocket.BinaryMessage, open); err != nil {
			t.Errorf("write open: %v", err)
			return
		}
		if connections.Add(1) == 1 {
			time.Sleep(50 * time.Millisecond)
			return
		}
		data, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Data{Data: &sessionv1.Data{Data: []byte("ok")}}})
		_ = conn.WriteMessage(websocket.BinaryMessage, data)
		select {}
	}))
	defer server.Close()

	var minted atomic.Int32
	client := New(Config{BridgeURL: server.URL, TokenProvider: func(context.Context) (string, error) {
		return fmt.Sprintf("LocalSession token-%d", minted.Add(1)), nil
	}})
	sess, err := client.Open(context.Background(), OpenRequest{NodeID: "node-1", SessionID: "session-1"}, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	buf := make([]byte, len("ok"))
	if _, err := io.ReadFull(sess, buf); err != nil {
		t.Fatalf("read after reconnect: %v", err)
	}
	first, second := <-headers, <-headers
	if first == "" || second == "" || first == second {
		t.Fatalf("reconnect Authorization = %q after open %q, want a newly minted credential", second, first)
	}
}

func TestSessionBindingDropReplayAndWriteCommand(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var connections atomic.Int32
	drop := make(chan struct{})
	commands := make(chan *sessionv1.Frame, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		for field, want := range map[string]string{
			"surface_owner": "device-control", "surface_id": "device-1", "transport": "device-media",
			"lease_id": "lease-1", "lease_epoch": "7", "policy_revision": "device-media-v1",
		} {
			if got := query.Get(field); got != want {
				t.Errorf("session query %s = %q, want %q", field, got, want)
			}
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		open, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Open{Open: &sessionv1.Open{SessionId: "media-1"}}})
		if err := conn.WriteMessage(websocket.BinaryMessage, open); err != nil {
			return
		}
		number := connections.Add(1)
		writeData := func(sequence uint64, data string) {
			encoded, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Data{Data: &sessionv1.Data{Sequence: sequence, Data: []byte(data)}}})
			_ = conn.WriteMessage(websocket.BinaryMessage, encoded)
		}
		if number == 1 {
			writeData(0, "a")
			writeData(1, "b")
			_, raw, readErr := conn.ReadMessage()
			if readErr == nil {
				var frame sessionv1.Frame
				if proto.Unmarshal(raw, &frame) == nil {
					commands <- &frame
				}
			}
			<-drop
			return
		}
		writeData(0, "a")
		writeData(1, "b")
		writeData(2, "c")
		select {}
	}))
	defer server.Close()

	client := New(Config{BridgeURL: server.URL})
	session, err := client.Open(context.Background(), OpenRequest{
		NodeID: "node-1", SessionID: "media-1", DropReplay: true,
		Binding: &SessionBinding{
			SurfaceOwner: "device-control", SurfaceID: "device-1", Transport: "device-media",
			LeaseID: "lease-1", LeaseEpoch: 7, PolicyRevision: "device-media-v1",
		},
	}, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if _, err := session.WriteCommand("cmd-1", []byte("hello")); err != nil {
		t.Fatalf("WriteCommand: %v", err)
	}
	select {
	case frame := <-commands:
		data := frame.GetData()
		if frame.Payload == nil || data == nil || data.GetCommandId() != "cmd-1" || string(data.GetData()) != "hello" {
			t.Fatalf("WriteCommand frame = %+v", frame)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive WriteCommand data")
	}
	first := make([]byte, 2)
	if _, err := io.ReadFull(session, first); err != nil || string(first) != "ab" {
		t.Fatalf("first read = %q, %v", first, err)
	}
	close(drop)
	next := make([]byte, 1)
	if _, err := io.ReadFull(session, next); err != nil || string(next) != "c" {
		t.Fatalf("read after replay = %q, %v", next, err)
	}
}

func TestSessionReportsReconnectExhaustion(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if connections.Add(1) > 1 {
			http.Error(w, "node offline", http.StatusServiceUnavailable)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		open, _ := proto.Marshal(&sessionv1.Frame{Payload: &sessionv1.Frame_Open{Open: &sessionv1.Open{SessionId: "session-2"}}})
		_ = conn.WriteMessage(websocket.BinaryMessage, open)
		_ = conn.Close()
	}))
	defer server.Close()

	client := New(Config{BridgeURL: server.URL})
	sess, err := client.Open(context.Background(), OpenRequest{NodeID: "node-1", SessionID: "session-2"}, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	result := make(chan error, 1)
	go func() {
		_, readErr := sess.Read(make([]byte, 1))
		result <- readErr
	}()
	select {
	case readErr := <-result:
		if readErr == nil || !strings.Contains(readErr.Error(), "reconnect exhausted") {
			t.Fatalf("Read error = %v, want reconnect exhaustion", readErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Read remained blocked after reconnect attempts")
	}
	status, ok := sess.TerminalStatus()
	if !ok || status.Code != "reconnect_exhausted" {
		t.Fatalf("TerminalStatus() = (%+v, %t), want reconnect_exhausted", status, ok)
	}
}

type relayRecorder struct {
	relayconnect.UnimplementedRelayServiceHandler
	request *relayv1.RelayCallRequest
}

func (r *relayRecorder) Call(_ context.Context, req *connect.Request[relayv1.RelayCallRequest]) (*connect.Response[relayv1.RelayCallResponse], error) {
	r.request = req.Msg
	return connect.NewResponse(&relayv1.RelayCallResponse{Outcome: relayv1.RelayCallOutcome_RELAY_CALL_OUTCOME_COMPLETED, Data: []byte("ok")}), nil
}

func TestCallProjectsRepeatedArgumentsWithoutCSVFlattening(t *testing.T) {
	recorder := &relayRecorder{}
	path, handler := relayconnect.NewRelayServiceHandler(recorder)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, path) {
			handler.ServeHTTP(w, req)
			return
		}
		http.NotFound(w, req)
	}))
	defer server.Close()

	client := New(Config{BridgeURL: server.URL})
	response, err := client.Call(context.Background(), CallRequest{
		NodeID: "node", Scenario: "system-monitor", Command: "metrics current",
		Args: []string{"a,b", "", "--json"}, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(response.Data) != "ok" {
		t.Fatalf("response data = %q", response.Data)
	}
	if got, want := recorder.request.GetArgs(), []string{"a,b", "", "--json"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}

func TestAuthTransportUsesProviderScheme(t *testing.T) {
	var authorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		authorization = req.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	transport := &authTransport{
		base: http.DefaultClient, ctx: context.Background(),
		tokenProvider: func(context.Context) (string, error) { return "LocalSession OS1.test", nil },
	}
	request, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := transport.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if got, want := authorization, "LocalSession OS1.test"; got != want {
		t.Fatalf("authorization = %q, want %q", got, want)
	}
}

func TestCallScenarioSaysWhichPermissionIsMissing(t *testing.T) {
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Vrooli-Retryable", "false")
		w.Header().Set("X-Vrooli-Missing-Scope", "system-monitor:write")
		w.Header().Set("X-Vrooli-Target-Detail", "not allowed there")
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(bridge.Close)
	_, err := New(Config{BridgeURL: bridge.URL}).CallScenario(context.Background(), ScenarioRequest{NodeID: "n", Scenario: "system-monitor", Procedure: "/s/M"})
	var failed *Error
	if !errors.As(err, &failed) || failed.Kind != ErrMissingScope || !failed.Final || failed.Scope != "system-monitor:write" || failed.Detail != "not allowed there" {
		t.Fatalf("error = %+v", err)
	}
}
