package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/integration-hub/cli/internal/testutil"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

func TestGoogleCommandsUseHubOwnerEndpointAndExplicitSendScope(t *testing.T) {
	var calls int
	server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Cf-Access-Jwt-Assertion") != "synthetic-owner" {
			t.Error("missing owner assertion")
		}
		switch r.URL.Path {
		case "/api/v1/integrations/google/oauth/start":
			var input struct {
				ProfileID         string `json:"profile_id"`
				RequestSendAccess bool   `json:"request_send_access"`
				Reauthorize       bool   `json:"reauthorize"`
			}
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&input) != nil || input.ProfileID != "profile" || input.RequestSendAccess != (calls == 2) || input.Reauthorize != (calls == 3) {
				t.Errorf("start request: %+v", input)
			}
		case "/api/v1/integrations/google/oauth/candidate":
			if r.Method != http.MethodPost {
				t.Errorf("candidate method %s", r.Method)
			}
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["candidate_id"] != "candidate" {
				t.Errorf("candidate: %+v", input)
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	for _, args := range [][]string{{"start", "--id", "profile"}, {"start", "--id", "profile", "--request-send-access"}, {"start", "--id", "profile", "--reauthorize"}, {"candidate-select", "--id", "candidate"}} {
		if _, err := googleCommand(context.Background(), server.Client(), server.URL, "synthetic-owner", args); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 4 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestGoogleCommandDoesNotFollowRedirectWithAssertion(t *testing.T) {
	var forwarded bool
	target := testutil.Server(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded = true }))
	server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	if _, err := googleCommand(context.Background(), server.Client(), server.URL, "synthetic-owner", []string{"candidate-get", "--id", "candidate"}); err == nil || forwarded {
		t.Fatalf("redirect accepted: %v forwarded=%v", err, forwarded)
	}
}

func TestGoogleProfileAndCandidateInspection(t *testing.T) {
	var seen []string
	server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPut {
			var input map[string]any
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["id"] != "profile" || input["client_id"] != "client" || input["redirect_uri"] != "https://mail.example.test/callback" || input["kind"] != "web" {
				t.Errorf("profile input: %+v", input)
			}
			if _, ok := input["client_secret"]; ok {
				t.Error("client secret sent as metadata")
			}
		} else if r.URL.Query().Get("id") == "" {
			t.Error("missing query id")
		}
		_, _ = w.Write([]byte(`{"id":"ok"}`))
	}))
	for _, args := range [][]string{{"profile-put", "--id", "profile", "--kind", "web", "--client-id", "client", "--redirect-uri", "https://mail.example.test/callback"}, {"profile-get", "--id", "profile"}, {"candidate-get", "--id", "candidate"}} {
		if _, err := googleCommand(context.Background(), server.Client(), server.URL, "synthetic-owner", args); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 3 || seen[0] != "PUT /api/v1/integrations/google/client-profile" || seen[1] != "GET /api/v1/integrations/google/client-profile" || seen[2] != "GET /api/v1/integrations/google/oauth/candidate" {
		t.Fatalf("calls %v", seen)
	}
}

func TestGoogleCandidateListUsesCursorWithoutID(t *testing.T) {
	server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/integrations/google/oauth/candidates" || r.URL.Query().Get("after") != "cursor" || r.URL.Query().Has("id") {
			t.Errorf("request: %s %s", r.Method, r.URL.String())
		}
		_, _ = w.Write([]byte(`{"candidates":[]}`))
	}))
	if _, err := googleCommand(context.Background(), server.Client(), server.URL, "synthetic-owner", []string{"candidate-list", "--after", "cursor"}); err != nil {
		t.Fatal(err)
	}
}

type bindFixture struct {
	commonv1connect.UnimplementedConnectionServiceHandler
	request *commonv1.ConnectionMutationRequest
}

func (f *bindFixture) BindConnection(_ context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	f.request = req.Msg
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: &commonv1.Connection{Id: req.Msg.ConnectionId}}), nil
}

func (f *bindFixture) DeleteConnection(_ context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	f.request = req.Msg
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: &commonv1.Connection{Id: req.Msg.ConnectionId}}), nil
}

func TestBindCLIForwardsStableRequestID(t *testing.T) {
	f := &bindFixture{}
	path, handler := commonv1connect.NewConnectionServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := testutil.Server(t, mux)
	t.Setenv("INTEGRATION_HUB_API_BASE", server.URL)
	old := os.Args
	defer func() { os.Args = old }()
	os.Args = []string{"integration-hub", "bind", "--id", "connection", "--scenario", "vrooli-mail", "--context", "mailbox", "--request-id", "stable-id"}
	main()
	if f.request == nil || f.request.RequestId != "stable-id" || f.request.BindingContext != "mailbox" {
		t.Fatalf("request %+v", f.request)
	}
	os.Args = []string{"integration-hub", "delete", "--id", "connection", "--request-id", "delete-id"}
	main()
	if f.request == nil || f.request.RequestId != "delete-id" || f.request.ConnectionId != "connection" {
		t.Fatalf("delete request %+v", f.request)
	}
}

type googleTestTransport func(*http.Request) (*http.Response, error)

func (f googleTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGoogleStartModifyFlag(t *testing.T) {
	client := &http.Client{Transport: googleTestTransport(func(r *http.Request) (*http.Response, error) {
		var input struct {
			Modify      bool `json:"request_modify_access"`
			Send        bool `json:"request_send_access"`
			Reauthorize bool `json:"reauthorize"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !input.Modify || input.Send || !input.Reauthorize {
			t.Fatalf("request %+v %v", input, err)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"status":"ok"}`))}, nil
	})}
	if _, err := googleCommand(context.Background(), client, "https://hub.example.test", "owner", []string{"start", "--id", "profile", "--request-modify-access", "--reauthorize"}); err != nil {
		t.Fatal(err)
	}
}
