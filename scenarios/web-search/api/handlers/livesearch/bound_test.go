package livesearch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/hostedsearch"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch/livesearch_v1connect"
	live "web-search/internal/livesearch"
)

func TestBoundSearchIsolation(t *testing.T) {
	calls := 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var in hostedsearch.BoundRequest
		if r.URL.Path != "/bound-search" || r.Method != "POST" || r.Header.Get("Cf-Access-Jwt-Assertion") != "signed" || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Query != "example" || in.ID != "research" || in.Limit != 10 || in.Connector != "exa" {
			t.Error("unexpected Hub request")
		}
		json.NewEncoder(w).Encode(hostedsearch.SearchPage{Results: []hostedsearch.RawResult{{URL: "https://private.example", Engine: "exa"}}})
	}))
	defer hub.Close()
	cache := live.NewCache(0, nil)
	cache.Put("example", 10, []live.Result{{URL: "public"}}, nil)
	svc := live.NewService(live.Deps{Cache: cache, Governor: live.NewGovernor(1, 0, nil)})
	h := NewConnectHandler(Deps{Service: svc, ResolveHub: func(context.Context) (string, error) { return hub.URL, nil }})
	req := connect.NewRequest(&pb.SearchBoundRequest{Query: "example"})
	if _, err := h.SearchBound(t.Context(), req); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatal(err)
	}
	req.Header().Set("Cf-Access-Jwt-Assertion", "signed")
	req.Header().Set("Authorization", "ignored")
	if _, err := h.SearchBound(t.Context(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal(err)
	}
	req.Msg.Provider = "exa"
	req.Msg.Connection = "research"
	req.Header().Set("X-Agent-Identity-Token", "agent")
	if _, err := h.SearchBound(t.Context(), req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatal(err)
	}
	req.Header().Del("X-Agent-Identity-Token")
	got, err := h.SearchBound(t.Context(), req)
	if err != nil || got.Msg.Cached || len(got.Msg.Results) != 1 || got.Msg.Results[0].Url != "https://private.example" || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected search: %v %v", got, err)
	}
	shared, _, ok := cache.Get("example", 10)
	if !ok || shared[0].URL != "public" {
		t.Fatal("private result entered shared cache")
	}
	got, err = h.SearchBound(t.Context(), req)
	if err != nil || !got.Msg.Degraded || calls != 1 {
		t.Fatal("budget ignored")
	}
}

func TestBoundRouteCannotFallback(t *testing.T) {
	r := mux.NewRouter()
	Module(live.NewService(live.Deps{}), nil).Mount(r)
	server := httptest.NewServer(r)
	defer server.Close()
	client := rpc.NewLiveSearchServiceClient(server.Client(), server.URL)
	_, err := client.SearchBound(t.Context(), connect.NewRequest(&pb.SearchBoundRequest{Query: "example"}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unexpected bound route: %v", err)
	}
}

func TestBoundSearchFailure(t *testing.T) {
	for _, status := range []int{401, 403, 404, 409, 503, 502, 307, 200} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Location", "/redirected")
			w.WriteHeader(status)
			w.Write([]byte("private"))
		}))
		p := boundProvider{resolve: func(context.Context) (string, error) { return server.URL, nil }}
		_, err := p.Search(t.Context(), "example", 1)
		server.Close()
		if err == nil || calls != 1 {
			t.Fatalf("status %d: %v calls=%d", status, err, calls)
		}
	}
}
