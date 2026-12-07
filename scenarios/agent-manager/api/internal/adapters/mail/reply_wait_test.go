package mail

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/servicetoken"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
)

type server struct {
	proposalsconnect.UnimplementedProposalsServiceHandler
	run, handle, auth string
}

func (s *server) GetReplyWaitForRun(_ context.Context, req *connect.Request[pb.GetReplyWaitForRunRequest]) (*connect.Response[pb.GetReplyWaitResponse], error) {
	s.run, s.handle, s.auth = req.Msg.RunId, req.Msg.Handle, req.Header().Get("Authorization")
	return connect.NewResponse(&pb.GetReplyWaitResponse{PossibleReplyCount: 1, ExpiresAtUnix: time.Now().Add(time.Hour).Unix()}), nil
}
func TestReplyWaitClientUsesDedicatedTokenAndExactRun(t *testing.T) {
	s := &server{}
	path, handler := proposalsconnect.NewProposalsServiceHandler(s)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	tokens := servicetoken.New(servicetoken.Config{Credential: func(context.Context) (string, error) { return "credential", nil }, Expect: servicetoken.ExpectIdentity(principal, "scenario-authenticator:vrooli-mail", scope)}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "synthetic", ExpiresAt: time.Now().Add(time.Hour), Subject: principal, Audience: "scenario-authenticator:vrooli-mail", Scopes: []string{scope}}, nil
	}))
	c := &ReplyWaitClient{Tokens: tokens, Client: ts.Client(), ResolveURL: func(context.Context) (string, error) { return ts.URL, nil }}
	run := uuid.New()
	status, err := c.StatusForRun(context.Background(), run, "opaque")
	if err != nil || status.Count != 1 || s.run != run.String() || s.handle != "opaque" || s.auth != "Bearer synthetic" {
		t.Fatalf("status=%+v err=%v request=%+v", status, err, s)
	}
}
