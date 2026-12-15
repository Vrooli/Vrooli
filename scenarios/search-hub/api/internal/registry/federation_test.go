package registry_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/connectxtest"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry/registry_v1connect"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"

	registryhandler "search-hub/handlers/registry"
	routinghandler "search-hub/handlers/routing"
	"search-hub/internal/routing"
)

type fixtureEndpoints map[string]string

func (e fixtureEndpoints) ResolveScenarioURL(_ context.Context, id string) (string, error) {
	if url, ok := e[id]; ok {
		return url, nil
	}
	return "", fmt.Errorf("unregistered scenario %q", id)
}

// TestRegisterThenFederate [REQ:REQ-P0-006] [REQ:REQ-P0-013]
// Use local HTTP peers so no live registry, provider or credential is changed.
func TestRegisterThenFederate(t *testing.T) {
	store, _ := newStore(t)
	endpoints := fixtureEndpoints{}
	peers := []struct{ group, leaf, kind string }{
		{"cli-health", "commands", "command"}, {"ui-health", "surfaces", "component"}, {"swarm-manager", "records", "record"}, {"fixture-owner", "items", "fixture"},
	}
	for _, peer := range peers {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/search" || r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"results":[{"name":%q,"score":0.9}]}`, peer.group)
		}))
		t.Cleanup(srv.Close)
		endpoints[peer.group] = srv.URL
	}
	router := routing.NewRouter(routing.Deps{Lister: store, Resolver: endpoints, Doer: &http.Client{}})
	rp, rh := registryconnect.NewRegistryServiceHandler(registryhandler.NewConnectHandler(registryhandler.Deps{Store: store}))
	qp, qh := routingconnect.NewRoutingServiceHandler(routinghandler.NewConnectHandler(routinghandler.Deps{Router: router}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: rp, Handler: rh}, connectx.ServiceMount{Path: qp, Handler: qh})
	registry := registryconnect.NewRegistryServiceClient(server.Client(), server.URL)
	queries := routingconnect.NewRoutingServiceClient(server.Client(), server.URL)
	var ids, types []string
	for i, peer := range peers {
		desc := validActive()
		desc.ProviderId = peer.group + "." + peer.leaf
		desc.ProviderGroup = peer.group
		desc.Type = peer.kind
		desc.Description = "Fixture for " + peer.group
		endpoint := desc.Endpoint.GetHttpJson()
		endpoint.ScenarioId = peer.group
		endpoint.Path = "/search"
		endpoint.BodyTemplate = `{"query":"{{query}}","limit":{{limit}}}`
		desc.StatusEndpoint.GetHttpJson().ScenarioId = peer.group
		reg, err := registry.RegisterProvider(t.Context(), connect.NewRequest(&registryv1.RegisterProviderRequest{Descriptor_: desc}))
		require.NoError(t, err)
		require.True(t, reg.Msg.Created)
		ids = append(ids, desc.ProviderId)
		types = append(types, desc.Type)
		if i < 2 {
			continue
		}
		result, err := queries.Query(t.Context(), connect.NewRequest(&routingv1.QueryRequest{Query: "restart a scenario", Types: types}))
		require.NoError(t, err)
		require.False(t, result.Msg.GetDegraded(), result.Msg.String())
		require.ElementsMatch(t, ids, result.Msg.GetCorporaSearched())
		require.Len(t, result.Msg.Groups, len(ids))
		for _, group := range result.Msg.Groups {
			require.Len(t, group.Hits, 1)
			owner, _, _ := strings.Cut(group.ProviderId, ".")
			require.Equal(t, owner, group.Hits[0].GetTitle())
		}
	}
}
