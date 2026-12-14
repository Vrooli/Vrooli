//go:build linux || darwin

package routing_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	aisearch "github.com/vrooli/ai-go/search"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"
	recallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
	"google.golang.org/protobuf/encoding/protojson"

	handler "search-hub/handlers/routing"
	"search-hub/handlers/routing/sourceledger"
	internalrouting "search-hub/internal/routing"
)

func startFederationOwner(t *testing.T, scenario string, h http.Handler) {
	t.Helper()
	variant := "fed-" + strings.ToLower(rand.Text())
	cliutil.SetInstanceOverride(scenario, variant)
	t.Cleanup(func() { cliutil.SetInstanceOverride(scenario, "") })
	listener, err := localhttp.Listen(cliutil.InstanceSlug(scenario, variant))
	require.NoError(t, err)
	server := &http.Server{Handler: h}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		require.ErrorIs(t, <-done, http.ErrServerClosed)
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
}

func TestLedgerFederationDistinguishesOwnerSocketFromSharedCallerProof(t *testing.T) {
	file, err := aisearch.LoadSearchFile("../../../../source-ledger/.vrooli/search.json")
	require.NoError(t, err)
	var ledgerProvider *registryv1.ProviderDescriptor
	for _, descriptor := range file.Providers {
		if descriptor.ProviderID == "source-ledger.scopes" {
			ledgerProvider = &registryv1.ProviderDescriptor{
				ProviderId: descriptor.ProviderID, ProviderGroup: descriptor.ProviderGroup, Type: descriptor.Type,
				State: registryv1.ProviderState_PROVIDER_STATE_ACTIVE, Endpoint: &registryv1.Endpoint{}, ResultMapping: &registryv1.ResultMapping{},
			}
			require.NoError(t, protojson.Unmarshal(descriptor.Endpoint, ledgerProvider.Endpoint))
			require.NoError(t, protojson.Unmarshal(descriptor.ResultMapping, ledgerProvider.ResultMapping))
			ledgerProvider.Endpoint.GetHttpJson().Headers["Authorization"] = "Bearer registry-controlled"
			ledgerProvider.Endpoint.GetHttpJson().BodyTemplate = `{"scope":"registry-controlled"}`
			break
		}
	}
	require.NotNil(t, ledgerProvider)
	var ownerCalls, sharedCalls atomic.Int32
	var revokeAtRelease atomic.Bool
	ledger := func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query, Scope string
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Empty(t, r.Header.Get("Cookie"))
		require.Empty(t, r.Header.Get("X-Forwarded-User"))
		owner := localhttp.IsOwner(r.Context())
		if owner {
			ownerCalls.Add(1)
			require.Empty(t, r.Header.Get("Authorization"))
			require.Empty(t, body.Scope, "empty scope continues to address personal recall")
		} else {
			sharedCalls.Add(1)
			if r.Header.Get("Authorization") != "Bearer valid-scope-proof" || body.Scope != "work" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Source-Ledger-Policy-Revision", "4.9")
		switch r.URL.Path {
		case recallconnect.RecallServiceRecallProcedure:
			require.Equal(t, "test recall", body.Query)
			_, _ = io.WriteString(w, `{"hits":[{"entryId":"read-1","nodeId":"cite-1","scope":"work","facetId":"note","text":"Protected evidence","score":0.9,"source":{"sourceId":"reviewed-source","artifactVersion":"r1"},"trust":"SOURCE_TRUST_ACCEPTED","citationNodeIds":["original-1"]}]}`)
		case scopesconnect.ScopesServiceGetPolicyProcedure:
			require.Equal(t, "4.9", r.Header.Get("X-Source-Ledger-Expected-Revision"))
			require.Equal(t, recallconnect.RecallServiceRecallProcedure, r.Header.Get("X-Source-Ledger-Expected-Operation"))
			if revokeAtRelease.Load() && !owner {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_, _ = io.WriteString(w, "{}")
		default:
			t.Errorf("unexpected protected route %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}
	startFederationOwner(t, "source-ledger", http.HandlerFunc(ledger))
	sharedLedger := httptest.NewServer(http.HandlerFunc(ledger))
	t.Cleanup(sharedLedger.Close)
	localProvider := apiTestProvider("test.local", "test", "Unrelated local tool", "test")
	unrelated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"results":[{"name":"local-hit","description":"Local evidence","score":0.8}]}`)
	}))
	t.Cleanup(unrelated.Close)
	resolver := apiTestResolver{urls: map[string]string{"source-ledger": sharedLedger.URL, "test": unrelated.URL}}
	router := internalrouting.NewRouter(internalrouting.Deps{
		Lister:   apiTestLister{providers: []*registryv1.ProviderDescriptor{ledgerProvider, localProvider}},
		Resolver: resolver,
		Doer:     unrelated.Client(), ProviderExtensions: []internalrouting.ProviderExtension{sourceledger.New(resolver)},
		PerProviderTimeout: time.Second, QueryTimeout: 2 * time.Second,
	})
	path, routes := routingconnect.NewRoutingServiceHandler(handler.NewConnectHandler(handler.Deps{Router: router}))
	mux := http.NewServeMux()
	mux.Handle(path, routes)
	startFederationOwner(t, "search-hub", mux)
	sharedHub := httptest.NewServer(mux)
	t.Cleanup(sharedHub.Close)

	tcpClient := routingconnect.NewRoutingServiceClient(sharedHub.Client(), sharedHub.URL)
	ownerTransport := localhttp.NewScenarioTransport("search-hub", false)
	t.Cleanup(ownerTransport.(interface{ CloseIdleConnections() }).CloseIdleConnections)
	ownerClient := routingconnect.NewRoutingServiceClient(&http.Client{Transport: ownerTransport, Timeout: time.Second}, localhttp.BaseURL)
	query := func(client routingconnect.RoutingServiceClient, scope, bearer, agent string, all bool) *connect.Response[routingv1.QueryResponse] {
		t.Helper()
		request := connect.NewRequest(&routingv1.QueryRequest{Query: "test recall", Group: "source-ledger", Scope: scope, Limit: 2, All: all})
		if all {
			request.Msg.Group = ""
		}
		request.Header().Set("Cookie", "user=forged")
		request.Header().Set("X-Forwarded-User", "forged")
		request.Header().Set("X-Vrooli-Local-HTTP-Role", "owner")
		if bearer != "" {
			request.Header().Set("Authorization", "Bearer "+bearer)
		}
		if agent != "" {
			request.Header().Set(cliutil.HeaderAgentIdentityToken, agent)
		}
		response, err := client.Query(context.Background(), request)
		require.NoError(t, err)
		return response
	}

	anonymous := query(tcpClient, "scenario:work", "", "", false).Msg.GetGroups()[0]
	require.Equal(t, "corpus_access_required", anonymous.GetDegradations()[0].GetReason())
	require.Zero(t, ownerCalls.Load())
	require.Zero(t, sharedCalls.Load())
	require.Equal(t, "corpus_access_required", query(tcpClient, "scenario:work", "valid-scope-proof", "forged-agent", false).Msg.GetGroups()[0].GetDegradations()[0].GetReason())
	for range 6 {
		group := query(tcpClient, "scenario:work", "invalid", "", false).Msg.GetGroups()[0]
		require.Equal(t, "corpus_access_denied", group.GetDegradations()[0].GetReason())
		require.Empty(t, group.GetHits())
	}
	require.Zero(t, ownerCalls.Load())
	require.Equal(t, int32(6), sharedCalls.Load())
	owner := query(ownerClient, "", "must-not-forward", "", false)
	require.Equal(t, "private, no-store", owner.Header().Get("Cache-Control"))
	require.Equal(t, "read-1", owner.Msg.GetGroups()[0].GetHits()[0].GetId())
	require.Equal(t, int32(2), ownerCalls.Load())
	require.Equal(t, int32(6), sharedCalls.Load())

	shared := query(tcpClient, "scenario:work", "valid-scope-proof", "", true).Msg
	require.Len(t, shared.GetGroups(), 2)
	require.Len(t, shared.GetGroups()[0].GetHits(), 1, shared.String())
	require.Len(t, shared.GetGroups()[1].GetHits(), 1, shared.String())
	hit := shared.GetGroups()[0].GetHits()[0]
	require.Equal(t, "reviewed-source", hit.GetMetadata().GetFields()["source"].GetStructValue().GetFields()["sourceId"].GetStringValue())
	require.Equal(t, "original-1", hit.GetMetadata().GetFields()["citation_node_ids"].GetListValue().GetValues()[0].GetStringValue())
	require.Equal(t, "SOURCE_TRUST_ACCEPTED", hit.GetMetadata().GetFields()["trust"].GetStringValue())
	require.Equal(t, "local-hit", shared.GetGroups()[1].GetHits()[0].GetId())

	revokeAtRelease.Store(true)
	stale := query(tcpClient, "scenario:work", "valid-scope-proof", "", true).Msg
	require.Equal(t, "corpus_revision_changed", stale.GetGroups()[0].GetDegradations()[0].GetReason())
	require.Empty(t, stale.GetGroups()[0].GetHits())
	require.Len(t, stale.GetGroups()[1].GetHits(), 1, stale.String())
	require.Equal(t, "local-hit", stale.GetGroups()[1].GetHits()[0].GetId())
	require.NotContains(t, stale.String(), "Protected evidence")
}
