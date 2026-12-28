package deploy

import (
	"connectrpc.com/connect"
	"context"
	"github.com/vrooli/api-core/servicetoken"
	"google.golang.org/protobuf/types/known/structpb"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	approvals "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/approvals/approvalsv1connect"
)

func TestGateRefusesUnboundOrIncompleteDecisions(t *testing.T) {
	for _, body := range []string{`{}`,
		`{"ready":true}`,
		`{"profile_id":"p","git_commit_hash":"other","ready":true,"platforms":[{"platform":"linux","required":true,"status":"approved"}]}`,
		`{"profile_id":"p","git_commit_hash":"abc","ready":true,"platforms":[{"platform":"linux","required":true,"status":"pending"}]}`,
		`{"profile_id":"p","git_commit_hash":"abc","ready":true,"platforms":[{"platform":"mac","required":true,"status":"approved"}]}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != approvals.ApprovalsServiceCheckReleaseGateProcedure || r.Method != "POST" {
				t.Errorf("unexpected route %s", r.URL.Path)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}))
		client := NewDMClientWithResolver(func(context.Context) (string, error) { return server.URL, nil }, server.Client())
		gate, err := client.CheckReleaseGate(t.Context(), "p", "abc")
		server.Close()
		if err == nil {
			if _, err := gate.PlatformStatus("linux"); err == nil {
				t.Fatalf("accepted %s", body)
			}
		}
	}
}

type approvalFixture struct {
	approvals.UnimplementedApprovalsServiceHandler
}

func (approvalFixture) CheckReleaseGate(_ context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	if req.Header().Get("Authorization") != "Bearer test-reader" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	fields := req.Msg.GetStructValue().AsMap()
	fields["ready"] = true
	fields["platforms"] = []any{map[string]any{"platform": "linux", "status": "approved", "required": true}}
	value, err := structpb.NewValue(fields)
	return connect.NewResponse(value), err
}

func TestReadGateWithScopedServiceIdentity(t *testing.T) {
	_, handler := approvals.NewApprovalsServiceHandler(approvalFixture{})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := NewDMClientWithResolver(func(context.Context) (string, error) { return server.URL, nil }, server.Client())
	if _, err := client.CheckReleaseGate(t.Context(), "p", "abc"); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous call: %v", err)
	}
	const subject = "scenario-to-desktop-deployment-reader"
	const audience = "scenario-authenticator:deployment-manager"
	const scope = "deployment-manager:read"
	tokens := servicetoken.New(servicetoken.Config{Name: "fixture", Expect: servicetoken.ExpectIdentity(subject, audience, scope), Credential: func(context.Context) (string, error) { return "fixture", nil }}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "test-reader", ExpiresAt: time.Now().Add(time.Hour), Subject: subject, Audience: audience, Scopes: []string{scope}}, nil
	}))
	client.reader = tokens.Interceptor()
	gate, err := client.CheckReleaseGate(t.Context(), "p", "abc")
	if err != nil || !gate.Ready {
		t.Fatalf("authenticated gate: %+v err=%v", gate, err)
	}
	if status, err := gate.PlatformStatus("linux"); err != nil || status != "approved" {
		t.Fatalf("platform=%s err=%v", status, err)
	}
}
