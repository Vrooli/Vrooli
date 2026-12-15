package routing_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"
	"google.golang.org/protobuf/types/known/structpb"

	handler "search-hub/handlers/routing"
	"search-hub/internal/subscriber"
)

func subscriberServer(t *testing.T, router handler.Querier, provider *subscriber.Provider) *httptest.Server {
	t.Helper()
	path, h := routingconnect.NewRoutingServiceHandler(handler.NewConnectHandler(handler.Deps{Router: router, Subscriber: provider}))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func subscriberRequest(token string, types ...string) *connect.Request[routingv1.QueryRequest] {
	if len(types) == 0 {
		types = []string{subscriber.ID}
	}
	req := connect.NewRequest(&routingv1.QueryRequest{Query: "arrival", Types: types, Limit: 2})
	if token != "" {
		req.Header().Set("Authorization", "Bearer "+token)
	}
	return req
}

func TestSubscriberOriginRequiresCurrentCallerEntitlementAndIsolatesCoverage(t *testing.T) {
	const issuer = "mock-subscription-authority"
	signer, err := consumeridentity.GenerateSigner("pilot-key", issuer, time.Hour)
	require.NoError(t, err)
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	jwks, err := keys.JWKS()
	require.NoError(t, err)
	var entitlementCalls atomic.Int32
	var revoked atomic.Bool
	var authorityOffline atomic.Bool
	authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/jwks.json":
			_, _ = w.Write(jwks)
		case "/api/v1/entitlements":
			entitlementCalls.Add(1)
			if authorityOffline.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			proof, err := consumeridentity.NewVerifier(keys, issuer, 0).Verify(raw)
			if err != nil || r.URL.Query().Get("user") != proof.Email {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			lease := entitlementclient.Payload{UserIdentity: proof.Email, NotAfter: time.Now().Add(time.Minute), Status: "active", Features: []string{subscriber.ID}}
			switch proof.Email {
			case "paid@example.test":
				if !revoked.Load() {
					lease.AppEntitlements = []entitlementclient.AppEntitlement{{AppKey: "search-hub", Status: "active", Features: []string{subscriber.ID}}}
				}
			case "sibling@example.test":
				lease.AppEntitlements = []entitlementclient.AppEntitlement{{AppKey: "other", Status: "active", Features: []string{subscriber.ID}}}
			case "wrong-identity@example.test":
				lease.UserIdentity = "paid@example.test"
				lease.AppEntitlements = []entitlementclient.AppEntitlement{{AppKey: "search-hub", Status: "active", Features: []string{subscriber.ID}}}
			}
			signed, err := entitlementclient.Sign(lease, signer.KeyID, signer.Private)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"lease": signed})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(authority.Close)
	corpusFile := filepath.Join(t.TempDir(), "reviewed.json")
	require.NoError(t, os.WriteFile(corpusFile, []byte(`{"version":1,"documents":[
	  {"id":"reviewed-1","title":"Arrival procedure","snippet":"Briefing followed by check-in.","source_url":"https://example.test/reviewed-1","source_version":"rev-7","publisher":"Pilot Publisher","rights_approval_ref":"internal-review-1"}
	]}`), 0600))
	config := map[string]string{
		"SEARCH_HUB_SUBSCRIBER_CORPUS_FILE": corpusFile,
		"SEARCH_HUB_SUBSCRIBER_LPBS_URL":    authority.URL,
		"SEARCH_HUB_SUBSCRIBER_LPBS_ISSUER": issuer,
	}
	provider, err := subscriber.FromEnvironment(func(key string) string { return config[key] })
	require.NoError(t, err)
	local := &fakeRouter{out: &routingv1.QueryResponse{Groups: []*routingv1.ProviderResultGroup{{ProviderId: "local.docs", Count: 1}}, CorporaSearched: []string{"local.docs"}}}
	server := subscriberServer(t, local, provider)
	client := routingconnect.NewRoutingServiceClient(server.Client(), server.URL)

	issue := func(email string) string {
		raw, _, err := signer.Sign(consumeridentity.Claims{Subject: email, Email: email})
		require.NoError(t, err)
		return raw
	}
	query := func(request *connect.Request[routingv1.QueryRequest]) *connect.Response[routingv1.QueryResponse] {
		response, err := client.Query(context.Background(), request)
		require.NoError(t, err)
		return response
	}
	reason := func(response *connect.Response[routingv1.QueryResponse], value string) {
		t.Helper()
		require.True(t, response.Msg.GetDegraded())
		require.Equal(t, value, response.Msg.GetDegradations()[0].GetReason())
		require.Empty(t, response.Msg.GetGroups()[0].GetHits())
		require.Empty(t, response.Msg.GetCorporaSearched())
		require.Empty(t, response.Header().Get(subscriber.ValidUntilHeader))
	}

	normal := subscriberRequest("bad proof", "doc")
	normal.Msg.All = true
	require.Equal(t, "local.docs", query(normal).Msg.GetGroups()[0].GetProviderId())
	require.Zero(t, entitlementCalls.Load())
	forged := subscriberRequest("")
	forged.Header().Set("X-User-Email", "paid@example.test")
	reason(query(forged), "entitlement_required")
	require.Zero(t, entitlementCalls.Load())

	paid := issue("paid@example.test")
	res := query(subscriberRequest(paid))
	require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	require.Contains(t, res.Header().Values("Vary"), "Authorization")
	require.NotEmpty(t, res.Header().Get(subscriber.ValidUntilHeader))
	hit := res.Msg.GetGroups()[0].GetHits()[0]
	require.Equal(t, "reviewed-1", hit.GetId())
	require.Equal(t, "https://example.test/reviewed-1", hit.GetPath())
	require.Equal(t, "rev-7", hit.GetMetadata().GetFields()["source_version"].GetStringValue())
	require.NotContains(t, hit.String(), "internal-review")
	require.Equal(t, []string{subscriber.ID}, res.Msg.GetCorporaSearched())
	require.Equal(t, int32(1), entitlementCalls.Load())

	reason(query(subscriberRequest(issue("outsider@example.test"))), "entitlement_required")
	reason(query(subscriberRequest(issue("sibling@example.test"))), "entitlement_required")
	reason(query(subscriberRequest(issue("wrong-identity@example.test"))), "entitlement_required")
	require.Equal(t, int32(4), entitlementCalls.Load())
	empty := subscriberRequest(paid)
	empty.Msg.Query = "unmatched"
	emptyReply := query(empty).Msg
	require.False(t, emptyReply.GetDegraded())
	require.Zero(t, emptyReply.GetGroups()[0].GetCount())
	require.Equal(t, []string{subscriber.ID}, emptyReply.GetCorporaSearched())

	revoked.Store(true)
	reason(query(subscriberRequest(paid)), "entitlement_required")
	authorityOffline.Store(true)
	reason(query(subscriberRequest(paid)), "unavailable")

	previousClock := signer.Now
	signer.Now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	expired := issue("paid@example.test")
	signer.Now = previousClock
	callsBefore := entitlementCalls.Load()
	reason(query(subscriberRequest(expired)), "entitlement_expired")
	require.Equal(t, callsBefore, entitlementCalls.Load())
}

func TestSubscriberTimeoutKeepsLocalCoverageAndStopsUpstreamCall(t *testing.T) {
	canceled := make(chan struct{})
	stop := make(chan struct{})
	host := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		select {
		case <-req.Context().Done():
			close(canceled)
		case <-stop:
		}
	}))
	defer close(stop)
	t.Cleanup(host.Close)
	config := map[string]string{"SEARCH_HUB_SUBSCRIBER_HOST_URL": host.URL, "SEARCH_HUB_SUBSCRIBER_TIMEOUT": "100ms"}
	provider, err := subscriber.FromEnvironment(func(key string) string { return config[key] })
	require.NoError(t, err)
	local := &fakeRouter{out: &routingv1.QueryResponse{
		Groups:          []*routingv1.ProviderResultGroup{{ProviderId: "local.docs", Count: 1}},
		CorporaSearched: []string{"local.docs"},
		Ranked:          []*routingv1.SearchHit{{ProviderId: "local.docs", Id: "local-1"}},
		Reranked:        true,
	}}
	server := subscriberServer(t, local, provider)
	client := routingconnect.NewRoutingServiceClient(server.Client(), server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	res, err := client.Query(ctx, subscriberRequest("test-token", subscriber.ID, "doc"))
	require.NoError(t, err)
	require.Equal(t, []string{"doc"}, local.lastReq.GetTypes())
	require.Equal(t, []string{"local.docs"}, res.Msg.GetCorporaSearched())
	require.Equal(t, "local-1", res.Msg.GetRanked()[0].GetId())
	require.Equal(t, "timeout", res.Msg.GetGroups()[1].GetDegradations()[0].GetReason())
	require.True(t, res.Msg.GetGroups()[1].GetDegraded())
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("subscriber upstream did not observe cancellation")
	}
}

type expiredSubscriberOrigin struct {
	routingconnect.UnimplementedRoutingServiceHandler
}

func (expiredSubscriberOrigin) Query(_ context.Context, req *connect.Request[routingv1.QueryRequest]) (*connect.Response[routingv1.QueryResponse], error) {
	if req.Msg.GetQuery() != "arrival" || req.Msg.GetLimit() != 2 ||
		len(req.Msg.GetTypes()) != 1 || req.Msg.GetTypes()[0] != subscriber.ID ||
		req.Msg.GetScope() != "" || req.Msg.GetExplain() ||
		req.Header().Get(subscriber.OriginOnlyHeader) != "1" || req.Header().Get("Authorization") != "Bearer test-token" ||
		req.Header().Get("X-Private-Context") != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unexpected relayed request"))
	}
	response := connect.NewResponse(&routingv1.QueryResponse{Groups: []*routingv1.ProviderResultGroup{{
		ProviderId: subscriber.ID, Count: 1, Hits: []*routingv1.SearchHit{{
			ProviderId: subscriber.ID, Id: "expired-hit",
			Metadata: &structpb.Struct{Fields: map[string]*structpb.Value{"source_version": structpb.NewStringValue("rev-1")}},
		}},
	}}})
	response.Header().Set(subscriber.ValidUntilHeader, time.Now().Add(-time.Second).Format(time.RFC3339Nano))
	return response, nil
}

func TestSubscriberRelayRespectsReleaseExpiryAndDoesNotRecurse(t *testing.T) {
	_, origin := routingconnect.NewRoutingServiceHandler(expiredSubscriberOrigin{})
	host := httptest.NewServer(origin)
	t.Cleanup(host.Close)
	provider, err := subscriber.FromEnvironment(func(key string) string {
		if key == "SEARCH_HUB_SUBSCRIBER_HOST_URL" {
			return host.URL
		}
		return ""
	})
	require.NoError(t, err)
	server := subscriberServer(t, &fakeRouter{err: errors.New("local router should not be consulted")}, provider)
	client := routingconnect.NewRoutingServiceClient(server.Client(), server.URL)
	request := subscriberRequest("test-token")
	request.Header().Set("X-Private-Context", "never forward")
	request.Msg.Scope = "scenario:personal"
	request.Msg.Explain = true
	response, err := client.Query(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, "entitlement_expired", response.Msg.GetDegradations()[0].GetReason())
	require.Empty(t, response.Msg.GetGroups()[0].GetHits())

	request = subscriberRequest("test-token")
	request.Header().Set(subscriber.OriginOnlyHeader, "1")
	response, err = client.Query(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, "unavailable", response.Msg.GetDegradations()[0].GetReason())
}

func TestSubscriberRejectsStrategyOverrideBeforeEitherDispatch(t *testing.T) {
	var calls atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		http.Error(w, "unexpected subscriber call", http.StatusBadGateway)
	}))
	t.Cleanup(host.Close)
	provider, err := subscriber.FromEnvironment(func(key string) string {
		if key == "SEARCH_HUB_SUBSCRIBER_HOST_URL" {
			return host.URL
		}
		return ""
	})
	require.NoError(t, err)
	local := &fakeRouter{out: &routingv1.QueryResponse{}}
	server := subscriberServer(t, local, provider)
	client := routingconnect.NewRoutingServiceClient(server.Client(), server.URL)
	for _, types := range [][]string{{subscriber.ID}, {subscriber.ID, "doc"}} {
		req := subscriberRequest("test-token", types...)
		req.Msg.StrategyName = "lexical-fallback"
		_, err = client.Query(t.Context(), req)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "types=%v", types)
	}
	require.Nil(t, local.lastReq)
	require.Zero(t, calls.Load())
}
