package handlers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
)

type recordingScenarioCaller struct {
	request nodereach.ScenarioRequest
	reply   func(methodInput []byte) []byte
}

func (c *recordingScenarioCaller) CallScenario(_ context.Context, request nodereach.ScenarioRequest) ([]byte, error) {
	c.request = request
	return c.reply(request.Body), nil
}

func TestRemoteConnectRelayForwardsReadOnlyJSONProcedure(t *testing.T) {
	caller := &recordingScenarioCaller{}
	caller.reply = func(body []byte) []byte {
		// Echo the decoded request into a simple known response by using the
		// dynamic method output on the relay side; here return a valid empty
		// ListAlertsResponse JSON would be wrong protocol, so construct proto.
		_, _, method, ok := resolveRemoteMethod("/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts")
		if !ok {
			t.Fatal("missing method descriptor")
		}
		req := dynamicpb.NewMessage(method.Input())
		if err := proto.Unmarshal(body, req); err != nil {
			t.Fatalf("decode relayed body: %v", err)
		}
		resp := dynamicpb.NewMessage(method.Output())
		wire, err := proto.Marshal(resp)
		if err != nil {
			t.Fatalf("marshal response: %v", err)
		}
		return wire
	}
	relay := &RemoteConnectRelay{caller: caller, log: logx.Default()}
	nextCalled := false
	handler := relay.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusTeapot)
	}))
	req := httptest.NewRequest(http.MethodPost,
		"/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts?node=node-1&binding=node-1/0/1",
		bytes.NewBufferString(`{"status":"active"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// No bridge reader is configured, so binding validation refuses the stale
	// or unverifiable target rather than forwarding it.
	if nextCalled || rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unverified binding: status=%d next=%v body=%s", rec.Code, nextCalled, rec.Body.String())
	}

	// Without a binding the relay forwards and re-encodes the response JSON.
	req = httptest.NewRequest(http.MethodPost,
		"/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts?node=node-1",
		bytes.NewBufferString(`{"status":"active"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || nextCalled {
		t.Fatalf("forward: status=%d next=%v body=%s", rec.Code, nextCalled, rec.Body.String())
	}
	if caller.request.NodeID != "node-1" || caller.request.Procedure != "/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts" {
		t.Fatalf("unexpected relay request: %+v", caller.request)
	}
	if err := protojson.Unmarshal(rec.Body.Bytes(), mustMethodOutput(t, "/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts")); err != nil {
		t.Fatalf("response is not valid protojson: %v (%s)", err, rec.Body.String())
	}
}

func TestRemoteConnectRelayRefusesMutationAndUnknownProcedures(t *testing.T) {
	relay := &RemoteConnectRelay{caller: &recordingScenarioCaller{reply: func([]byte) []byte { return nil }}, log: logx.Default()}
	handler := relay.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/vrooli.system_monitor.v1.alerts.AlertsService/AcknowledgeAlert?node=node-1", http.StatusForbidden},
		{"/vrooli.system_monitor.v1.capacity.CapacityService/SetCapacityPolicy?node=node-1", http.StatusForbidden},
		{"/vrooli.system_monitor.v1.metrics.MetricsService/NotARealMethod?node=node-1", http.StatusNotFound},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: status=%d want %d body=%s", tc.path, rec.Code, tc.status, rec.Body.String())
		}
	}
}

func TestRemoteConnectRelayPassesThroughLocalRequests(t *testing.T) {
	relay := &RemoteConnectRelay{caller: &recordingScenarioCaller{reply: func([]byte) []byte { return nil }}, log: logx.Default()}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	req := httptest.NewRequest(http.MethodPost, "/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts", nil)
	rec := httptest.NewRecorder()
	relay.Wrap(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("local request was intercepted: %d", rec.Code)
	}
}

func mustMethodOutput(t *testing.T, path string) *dynamicpb.Message {
	t.Helper()
	_, _, method, ok := resolveRemoteMethod(path)
	if !ok {
		t.Fatal("missing method")
	}
	return dynamicpb.NewMessage(method.Output())
}
