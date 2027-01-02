package gitsource_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	gitsourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	handlersgitsource "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/gitsource"
	internal "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/gitsource"
)

// TestIsolatedDesktopRoundTripConsumerHelper is the dedicated handler
// integration helper for the isolated desktop Git round trip. It lives in the
// external test package so it can import the real public Onboarding Git Connect
// handler package (which imports internal/gitsource) without creating an import
// cycle, while reusing the existing bundled desktop fixture and assertions.
func TestIsolatedDesktopRoundTripConsumerHelper(t *testing.T) {
	internal.RunIsolatedDesktopRoundTripConsumer(t, newIsolatedDesktopConnectTransport)
}

type isolatedDesktopConnectTransport struct {
	primary gitsourceconnect.GitSourceServiceClient
	clients map[string]gitsourceconnect.GitSourceServiceClient
}

// newIsolatedDesktopConnectTransport mounts the production onboarding handler
// Module (mutation authorization plus the request proof forwarder) with the
// existing verified local human fixture for each local test identity and
// returns a real generated Connect client. No fake producer, relaxed
// authorization or network is involved. Each identity has its own single
// provider mount because the local provider rejects a request with another
// provider's token instead of falling through.
func newIsolatedDesktopConnectTransport(t *testing.T, service *internal.Service, tokens ...string) internal.IsolatedDesktopConnectTransport {
	t.Helper()
	if len(tokens) == 0 || tokens[0] == "" {
		t.Fatal("isolated desktop handler transport needs the primary local identity")
	}
	router := mux.NewRouter()
	handlersgitsource.Module(service).Mount(router)
	transport := &isolatedDesktopConnectTransport{clients: make(map[string]gitsourceconnect.GitSourceServiceClient, len(tokens))}
	for _, token := range tokens {
		if token == "" {
			continue
		}
		auth := internal.IsolatedDesktopHandlerAuthForTest(token)
		server := httptest.NewServer(authn.Middleware(auth)(router))
		t.Cleanup(server.Close)
		client := gitsourceconnect.NewGitSourceServiceClient(server.Client(), server.URL)
		transport.clients[token] = client
		if token == tokens[0] {
			transport.primary = client
		}
	}
	return transport
}

func (c *isolatedDesktopConnectTransport) clientFor(token string) gitsourceconnect.GitSourceServiceClient {
	if token == "" {
		return c.primary
	}
	if client, ok := c.clients[token]; ok {
		return client
	}
	return c.primary
}

func isolatedDesktopLocalRequest[T any](message *T, token string) *connect.Request[T] {
	request := connect.NewRequest(message)
	if token != "" {
		request.Header().Set("Authorization", "LocalSession "+token)
	}
	return request
}

func (c *isolatedDesktopConnectTransport) Inspect(ctx context.Context, token string, message *gitsourcev1.InspectGitSourceRequest) (*gitsourcev1.InspectGitSourceResponse, error) {
	response, err := c.clientFor(token).InspectGitSource(ctx, isolatedDesktopLocalRequest(message, token))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (c *isolatedDesktopConnectTransport) Execute(ctx context.Context, token string, message *gitsourcev1.ExecuteGitSourceRequest) (*gitsourcev1.ExecuteGitSourceResponse, error) {
	response, err := c.clientFor(token).ExecuteGitSource(ctx, isolatedDesktopLocalRequest(message, token))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (c *isolatedDesktopConnectTransport) Bind(ctx context.Context, token string, message *gitsourcev1.BindGitSourceRequest) (*gitsourcev1.ExecuteGitSourceResponse, error) {
	response, err := c.clientFor(token).BindGitSource(ctx, isolatedDesktopLocalRequest(message, token))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (c *isolatedDesktopConnectTransport) Plan(ctx context.Context, token string, message *gitsourcev1.PlanGitSourceRequest) (*gitsourcev1.PlanGitSourceResponse, error) {
	response, err := c.clientFor(token).PlanGitSource(ctx, isolatedDesktopLocalRequest(message, token))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}
