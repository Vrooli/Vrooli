package surfaces

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	surfacesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	inventory "portal/internal/surfaces"
)

func TestComputeSessionCatalog(t *testing.T) {
	path := t.TempDir() + "/session"
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", path)
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	var calls atomic.Int32
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Vrooli-Local-Session") != "fixture" || r.Header.Get("Authorization") != "" {
			t.Error("incorrect session relay")
		}
		w.Header().Set("Content-Type", "application/proto")
		w.WriteHeader(http.StatusOK)
	}))
	defer manager.Close()
	provider := inventory.ComputeProvider{ResolveURL: func(context.Context, string) (string, error) { return manager.URL, nil }}
	catalog, err := inventory.NewCatalog([]inventory.Source{{Owner: "compute-manager", Provider: provider}}, time.Second, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(catalog).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := rpc.NewSurfaceCatalogServiceClient(server.Client(), server.URL)
	for _, tc := range []struct {
		token, state string
		count        int32
	}{{"", "unavailable", 0}, {"invalid", "unavailable", 0}, {"fixture", "ready", 1}, {"", "unavailable", 1}} {
		req := connect.NewRequest(&surfacesv1.ListRequest{})
		req.Header().Set("X-Vrooli-Local-Session", tc.token)
		res, err := client.List(context.Background(), req)
		if err != nil || len(res.Msg.Sources) != 1 || res.Msg.Sources[0].State != tc.state || calls.Load() != tc.count {
			t.Fatalf("want %s, got %v, calls=%d err=%v", tc.state, res, calls.Load(), err)
		}
	}
}
