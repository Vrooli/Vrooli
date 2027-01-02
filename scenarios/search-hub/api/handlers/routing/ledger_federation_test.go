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
	filesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files"
	filesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files/filesv1connect"
	recallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
	"google.golang.org/protobuf/encoding/protojson"

	handler "search-hub/handlers/routing"
	"search-hub/handlers/routing/sourceledger"
	internalrouting "search-hub/internal/routing"
	"search-hub/internal/subscriber"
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
	var mixed atomic.Bool
	recallSent := make(chan struct{}, 1)
	releaseStarted := make(chan struct{}, 1)
	var revokeAtRelease, corrected, missingProjection, wrongScope, conflict, ambiguous, malformed atomic.Bool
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
		if !missingProjection.Load() {
			w.Header().Set("X-Source-Ledger-Recall-Revision", "projection-a")
		}
		switch r.URL.Path {
		case recallconnect.RecallServiceRecallProcedure:
			require.Equal(t, "test recall", body.Query)
			if conflict.Load() {
				w.WriteHeader(http.StatusConflict)
				return
			}
			returnedScope := "work"
			if owner && !wrongScope.Load() {
				returnedScope = "agent-memory"
			}
			_, _ = io.WriteString(w, `{"hits":[{"entryId":"read-1","nodeId":"cite-1","scope":"`+returnedScope+`","facetId":"note","text":"Protected evidence","score":0.9,"source":{"sourceId":"reviewed-source","artifactVersion":"r1"},"trust":"SOURCE_TRUST_ACCEPTED","citationNodeIds":["original-1"]}]}`)
			if mixed.Load() {
				select {
				case recallSent <- struct{}{}:
				default:
				}
			}
		case scopesconnect.ScopesServiceGetPolicyProcedure:
			if mixed.Load() {
				select {
				case releaseStarted <- struct{}{}:
				default:
				}
			}
			require.Equal(t, "4.9", r.Header.Get("X-Source-Ledger-Expected-Revision"))
			require.Equal(t, recallconnect.RecallServiceRecallProcedure, r.Header.Get("X-Source-Ledger-Expected-Operation"))
			if ambiguous.Load() {
				w.Header().Add("X-Source-Ledger-Recall-Revision", "projection-b")
			}
			if malformed.Load() {
				_, _ = io.WriteString(w, "truncated")
				return
			}
			if corrected.Load() {
				w.Header().Set("X-Source-Ledger-Recall-Revision", "projection-b")
			}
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
	routerDeps := internalrouting.Deps{
		Lister:   apiTestLister{providers: []*registryv1.ProviderDescriptor{ledgerProvider, localProvider}},
		Recorder: delayedRecorder{advance: func(time.Duration) {}},
		Resolver: resolver,
		Doer:     unrelated.Client(), ProviderExtensions: []internalrouting.ProviderExtension{sourceledger.New(resolver)},
		PerProviderTimeout: time.Second, QueryTimeout: 2 * time.Second,
	}
	router := internalrouting.NewRouter(routerDeps)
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
		request.Header().Set("Search-Hub-Timing", "1")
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
		require.Empty(t, response.Header().Get("Server-Timing"))
		require.Empty(t, response.Header().Get("Search-Hub-Telemetry"))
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

	for _, tc := range []struct {
		flag   *atomic.Bool
		reason string
	}{
		{&corrected, "corpus_revision_changed"},
		{&ambiguous, "corpus_revision_changed"},
		{&malformed, "corpus_revision_changed"},
		{&missingProjection, "corpus_revision_unavailable"},
		{&conflict, "corpus_access_unavailable"},
	} {
		tc.flag.Store(true)
		response := query(tcpClient, "scenario:work", "valid-scope-proof", "", true).Msg
		tc.flag.Store(false)
		require.NotContains(t, response.String(), "Protected evidence")
		require.Empty(t, response.GetGroups()[0].GetHits())
		require.Equal(t, tc.reason, response.GetGroups()[0].GetDegradations()[0].GetReason())
		require.Equal(t, "local-hit", response.GetGroups()[1].GetHits()[0].GetId())
	}
	wrongScope.Store(true)
	mismatched := query(ownerClient, "", "", "", false).Msg
	wrongScope.Store(false)
	require.NotContains(t, mismatched.String(), "Protected evidence")
	require.Equal(t, "corpus_scope_mismatch", mismatched.GetGroups()[0].GetDegradations()[0].GetReason())

	t.Run("withdrawal during subscriber wait", func(t *testing.T) {
		mixed.Store(true)
		defer mixed.Store(false)
		defer corrected.Store(false)
		var stall atomic.Bool
		cancelled := make(chan struct{})
		host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-recallSent:
			case <-r.Context().Done():
				return
			}
			if stall.Load() {
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-r.Context().Done():
					close(cancelled)
				case <-time.After(2 * time.Second):
					t.Error("hosted request outlived federation budget")
				}
				return
			}
			// Keep the hosted leg open while the owner corrects the local record.
			select {
			case <-releaseStarted:
				t.Error("released local evidence before hosted leg completed")
			case <-time.After(50 * time.Millisecond):
			}
			corrected.Store(true)
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer host.Close()
		provider, err := subscriber.FromEnvironment(func(k string) string {
			if k == "SEARCH_HUB_SUBSCRIBER_HOST_URL" {
				return host.URL
			}
			return ""
		})
		require.NoError(t, err)
		routerDeps.FederationTimeout = 300 * time.Millisecond
		hub := subscriberServer(t, internalrouting.NewRouter(routerDeps), provider)
		req := connect.NewRequest(&routingv1.QueryRequest{Query: "test recall", Scope: "scenario:work", Limit: 2, All: true, Types: []string{subscriber.ID}})
		req.Header().Set("Authorization", "Bearer valid-scope-proof")
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		resp, err := routingconnect.NewRoutingServiceClient(hub.Client(), hub.URL).Query(ctx, req)
		require.NoError(t, err)
		require.True(t, corrected.Load())
		require.NotContains(t, resp.Msg.String(), "Protected evidence")
		require.Equal(t, "corpus_revision_changed", resp.Msg.GetGroups()[0].GetDegradations()[0].GetReason())
		require.Equal(t, "local-hit", resp.Msg.GetGroups()[1].GetHits()[0].GetId())
		// A stalled hosted leg must leave time for the local release check.
		corrected.Store(false)
		stall.Store(true)
		next, err := routingconnect.NewRoutingServiceClient(hub.Client(), hub.URL).Query(ctx, req)
		require.NoError(t, err)
		require.Equal(t, "read-1", next.Msg.GetGroups()[0].GetHits()[0].GetId())
		require.Equal(t, "timeout", next.Msg.GetGroups()[2].GetDegradations()[0].GetReason())
		select {
		case <-cancelled:
		case <-ctx.Done():
			t.Fatal("hosted request was not cancelled")
		}

	})

	revokeAtRelease.Store(true)
	stale := query(tcpClient, "scenario:work", "valid-scope-proof", "", true).Msg
	require.Equal(t, "corpus_revision_changed", stale.GetGroups()[0].GetDegradations()[0].GetReason())
	require.Empty(t, stale.GetGroups()[0].GetHits())
	require.Len(t, stale.GetGroups()[1].GetHits(), 1, stale.String())
	require.Equal(t, "local-hit", stale.GetGroups()[1].GetHits()[0].GetId())
	require.NotContains(t, stale.String(), "Protected evidence")
}

type ledgerRankSpy struct{ calls atomic.Int32 }

func (s *ledgerRankSpy) Available(context.Context) bool { return true }
func (s *ledgerRankSpy) Rerank(_ context.Context, _ string, hits []*routingv1.SearchHit) ([]*routingv1.SearchHit, error) {
	s.calls.Add(1)
	return hits, nil
}

func TestResearchTopicPreservesPrivateGroupingAndScope(t *testing.T) {
	file, err := aisearch.LoadSearchFile("../../../../source-ledger/.vrooli/search.json")
	require.NoError(t, err)
	var research *registryv1.ProviderDescriptor
	for _, d := range file.Providers {
		if d.ProviderID != "source-ledger.research" {
			continue
		}
		research = apiTestProvider(d.ProviderID, d.ProviderGroup, d.Description, d.Type)
		research.Type = d.Type
		require.NoError(t, protojson.Unmarshal(d.Endpoint, research.Endpoint))
		require.NoError(t, protojson.Unmarshal(d.ResultMapping, research.ResultMapping))
	}
	require.NotNil(t, research)
	var calls atomic.Int32
	var wrong, withdrawn atomic.Bool
	check := connect.NewUnaryHandler(filesconnect.FilesServiceCheckCitationsProcedure, func(ctx context.Context, req *connect.Request[filesv1.CheckCitationsRequest]) (*connect.Response[filesv1.CheckCitationsResponse], error) {
		if !localhttp.IsOwner(ctx) || len(req.Msg.Citations) != 1 || req.Msg.Citations[0].Revision != "version1" {
			t.Error("missing owner citation")
		}
		return connect.NewResponse(&filesv1.CheckCitationsResponse{Current: !withdrawn.Load()}), nil
	})
	startFederationOwner(t, "source-ledger", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == filesconnect.FilesServiceCheckCitationsProcedure {
			check.ServeHTTP(w, r)
			return
		}
		calls.Add(1)
		var body struct{ Query, Topic string }
		if !localhttp.IsOwner(r.Context()) || json.NewDecoder(r.Body).Decode(&body) != nil || body.Topic != "discovery" {
			t.Error("missing owner or topic")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if wrong.Load() {
			_, _ = io.WriteString(w, `{"hits":[{"path":"topics/foreign/secret.md","citation":"foreign","snippet":"out of scope","score":0.8}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"hits":[{"path":"topics/discovery/DECISIONS.md","citation":"topics/discovery/DECISIONS.md#L2-L3","revision":"version1","snippet":"Rejected prototype","topic":"discovery","feed":"decisions","lineStart":2,"lineEnd":3,"modifiedAt":"2026-12-12T03:00:00Z","truncated":true,"score":0.8}]}`)
	}))
	local := apiTestProvider("test.local", "test", "Unrelated tool", "test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"results":[{"name":"local-hit","description":"Local evidence","score":0.8}]}`)
	}))
	defer server.Close()
	spy := &ledgerRankSpy{}
	resolver := apiTestResolver{urls: map[string]string{"test": server.URL}}
	router := internalrouting.NewRouter(internalrouting.Deps{Lister: apiTestLister{providers: []*registryv1.ProviderDescriptor{research, local}}, Resolver: resolver, Doer: server.Client(), Reranker: spy, ProviderExtensions: []internalrouting.ProviderExtension{sourceledger.New(resolver)}})
	path, h := routingconnect.NewRoutingServiceHandler(handler.NewConnectHandler(handler.Deps{Router: router}))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	startFederationOwner(t, "search-hub", mux)
	transport := localhttp.NewScenarioTransport("search-hub", false)
	defer transport.(interface{ CloseIdleConnections() }).CloseIdleConnections()
	client := routingconnect.NewRoutingServiceClient(&http.Client{Transport: transport}, localhttp.BaseURL)
	query := func(scope string) *routingv1.QueryResponse {
		resp, err := client.Query(t.Context(), connect.NewRequest(&routingv1.QueryRequest{Query: "prior decision", Scope: scope, All: true, Limit: 2}))
		require.NoError(t, err)
		require.Len(t, resp.Msg.Groups, 2)
		require.Equal(t, research.ProviderId, resp.Msg.Groups[0].ProviderId)
		require.Len(t, resp.Msg.Groups[1].Hits, 1)
		return resp.Msg
	}
	for _, scope := range []string{"scenario:discovery", "path:topics/discovery/private", "path:topics/..", "path:other"} {
		g := query(scope).Groups[0]
		require.Empty(t, g.Hits)
		require.Equal(t, "corpus_scope_unsupported", g.Degradations[0].Reason)
	}
	require.Zero(t, calls.Load())
	good := query("path:topics/discovery/")
	require.Empty(t, good.Ranked)
	require.Len(t, good.Groups[0].Hits, 1)
	hit := good.Groups[0].Hits[0]
	require.Equal(t, "Rejected prototype", hit.Snippet)
	require.True(t, hit.Metadata.Fields["truncated"].GetBoolValue())
	require.Equal(t, "2026-12-12T03:00:00Z", hit.Metadata.Fields["modified_at"].GetStringValue())
	withdrawn.Store(true)
	stale := query("path:topics/discovery")
	require.Equal(t, "corpus_revision_changed", stale.Groups[0].Degradations[0].Reason)
	for _, text := range []string{"Rejected prototype", "DECISIONS.md", "version1"} {
		require.NotContains(t, stale.String(), text)
	}
	wrong.Store(true)
	bad := query("path:topics/discovery")
	require.Equal(t, "corpus_scope_mismatch", bad.Groups[0].Degradations[0].Reason)
	require.NotContains(t, bad.String(), "foreign")
	require.NotContains(t, bad.String(), "out of scope")
	require.EqualValues(t, 3, calls.Load())
	require.Zero(t, spy.calls.Load())
}
