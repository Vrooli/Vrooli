package livesearch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch/livesearch_v1connect"
)

func TestOwnerRoute(t *testing.T) {
	req := connect.NewRequest(&pb.SearchBoundRequest{Query: "example"})
	for _, tc := range [][4]string{
		{"http://remote.example", "research", "exa", "signed"},
		{"https://user:password@host", "research", "exa", "signed"},
		{"https://host", "", "exa", "signed"},
		{"https://host", "research", "", "signed"},
		{"https://host", "research", "exa", ""},
	} {
		req.Msg.Connection, req.Msg.Provider = tc[1], tc[2]
		if _, err := boundClient(tc[0], req, tc[3]); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != rpc.LiveSearchServiceSearchBoundProcedure || r.Header.Get("Cf-Access-Jwt-Assertion") != "signed" {
			t.Error("incorrect account routing")
		}
		http.Redirect(w, r, "/unexpected", 307)
	}))
	defer server.Close()
	client, err := boundClient(server.URL, req, "signed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.SearchBound(t.Context(), req); err == nil || calls != 1 {
		t.Fatal("redirect followed or no request")
	}
}

func TestOwnerAssertionNeverReadForAgents(t *testing.T) {
	reads := 0
	h := handlers{getenv: func(name string) string {
		if name != "CF_ACCESS_JWT_ASSERTION" {
			t.Fatal("unexpected variable")
		}
		reads++
		return "fixture"
	}}
	for _, creds := range []cliutil.AgentCredentials{{BaselineToken: "agent"}, {OperationToken: "grant"}, {LegacyToken: "legacy"}, {}} {
		h.agentCredentials = func(context.Context) (cliutil.AgentCredentials, error) { return creds, nil }
		got, err := h.ownerAssertion(t.Context())
		if creds == (cliutil.AgentCredentials{}) {
			if err != nil || got != "fixture" || reads != 1 {
				t.Fatal("missing owner assertion")
			}
		} else if err == nil || reads != 0 || got != "" {
			t.Fatal("agent read owner assertion")
		}
	}
}
