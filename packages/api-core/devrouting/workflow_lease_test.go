package devrouting_test

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	"github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
)

// This is the actual routed-storage contract shared by scaffolded APIs.
// A UI assertion about an example domain cannot prove a pool generation.
func TestRoutedWorkflowLeaseKeepsSentinelOutOfPrimary(t *testing.T) {
	for _, shape := range []string{"sql", "paired", "pinned"} {
		t.Run(shape, func(t *testing.T) {
			writeMode(t, "development")
			t.Setenv(apihttp.TestModeForceEnableEnv, "")
			db := openRouted(t)
			if _, err := db.ExecContext(t.Context(), "CREATE TABLE effects(value TEXT)"); err != nil {
				t.Fatal(err)
			}
			db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
				if _, err := pool.ExecContext(ctx, "CREATE TABLE effects(value TEXT)"); err != nil {
					return err
				}
				_, err := pool.ExecContext(ctx, "INSERT INTO effects VALUES ('routed-smoke-001')")
				return err
			})
			root := t.TempDir()
			roots := filerouting.New(storage.Paths{ConfigDir: filepath.Join(root, "config"), DataDir: filepath.Join(root, "data"), CacheDir: filepath.Join(root, "cache"), LogsDir: filepath.Join(root, "logs"), StateDir: filepath.Join(root, "state")})
			routes := http.NewServeMux()
			service := devrouting.NewService(db, roots)
			enabled := false
			switch shape {
			case "sql":
				enabled = devrouting.Register(routes, db)
			case "paired":
				enabled = devrouting.RegisterWithFileRoots(routes, db, roots)
			case "pinned":
				enabled = devrouting.RegisterWithFileRootsService(routes, db, roots, service)
			}
			if !enabled {
				t.Fatal("development route unavailable")
			}
			routes.HandleFunc("/probe", func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				if shape != "sql" {
					_, fileErr := roots.Pick(ctx, storage.ClassData)
					_, reqErr := roots.PickRequired(ctx, storage.ClassData)
					if (fileErr == nil) != (reqErr == nil) {
						t.Error("optional and required file routing disagreed on explicit lease")
					}
					if fileErr != nil {
						http.Error(w, "invalid file lease", 503)
						return
					}
				}
				if r.Method == http.MethodPost {
					if _, err := db.ExecContext(ctx, "INSERT INTO effects VALUES ('isolated-write')"); err != nil {
						http.Error(w, "invalid SQL lease", 503)
						return
					}
				}
				var sentinel, writes int
				if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FILTER (WHERE value='routed-smoke-001'), COUNT(*) FILTER (WHERE value='isolated-write') FROM effects").Scan(&sentinel, &writes); err != nil {
					http.Error(w, "read unavailable", 503)
					return
				}
				fmt.Fprintf(w, "%d/%d", sentinel, writes)
			})
			handler := apihttp.TestModeMiddleware(routes)
			if shape == "pinned" {
				handler = service.PinnedTestModeMiddleware(routes)
			}
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			client := routing_v1connect.NewRoutingServiceClient(server.Client(), server.URL)
			install := func(id string) {
				t.Helper()
				resp, err := client.InstallTestPool(t.Context(), connect.NewRequest(&routingv1.InstallTestPoolRequest{
					Dsn: filepath.Join(t.TempDir(), "lease.db"), LeaseId: id, EmptyConfig: true,
				}))
				if err != nil || resp.Msg.GetActiveLeaseId() != id {
					t.Fatalf("install failed: %v", err)
				}
			}
			clear := func(id string) {
				t.Helper()
				if _, err := client.ClearTestPool(t.Context(), connect.NewRequest(&routingv1.ClearTestPoolRequest{LeaseId: id})); err != nil {
					t.Fatal(err)
				}
			}
			check := func(method, id string, status int, body string) {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), method, server.URL+"/probe", nil)
				if err != nil {
					t.Fatal(err)
				}
				if id != "" {
					req.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
					req.Header.Set(apihttp.TestLeaseHeader, id)
				}
				response, err := server.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				raw, err := io.ReadAll(response.Body)
				if err != nil || response.StatusCode != status || body != "" && string(raw) != body {
					t.Fatalf("%s %q: got %d %q, want %d %q, err %v", method, id, response.StatusCode, raw, status, body, err)
				}
			}
			check("POST", "retired", 503, "")
			install("first")
			check("GET", "", 200, "0/0")
			check("GET", "first", 200, "1/0")
			check("POST", "first", 200, "1/1")
			check("POST", "wrong", 503, "")
			clear("first")
			check("POST", "first", 503, "")
			install("replacement")
			check("POST", "first", 503, "")
			check("GET", "replacement", 200, "1/0")
			check("GET", "", 200, "0/0")
			// A verified delegate is not the owner even with the exact current ID.
			delegated := identity.WithPrincipal(t.Context(), identity.Principal{Subject: "test-agent", Kind: identity.ActorAgent, Verified: true})
			for _, path := range []string{"/probe", routing_v1connect.RoutingServiceClearTestPoolProcedure} {
				req := httptest.NewRequestWithContext(delegated, http.MethodPost, path, nil)
				if path == "/probe" {
					req.Header.Set(apihttp.TestModeHeader, "1")
					req.Header.Set(apihttp.TestLeaseHeader, "replacement")
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				if w.Code != http.StatusForbidden {
					t.Fatalf("delegated caller reached %s: %d", path, w.Code)
				}
			}
			check("GET", "replacement", 200, "1/0")
			clear("replacement")
			check("GET", "", 200, "0/0")
		})
	}
}
