package devrouting_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	"github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
)

func TestIsolatedRoutesRequireExactLeaseAndNeverFallThrough(t *testing.T) {
	for _, paired := range []bool{false, true} {
		t.Run(fmt.Sprintf("sql=%t", paired), func(t *testing.T) {
			writeMode(t, "development")
			var db *database.RoutedDB
			if paired {
				db = openRouted(t)
			}
			primary := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "primary") })
			var dirs []string
			h := devrouting.WithIsolatedRoutes(primary, db, func(ws devrouting.Workspace) http.Handler {
				if (ws.Database != nil) != paired || paired && ws.Database == db.Primary() {
					t.Error("incorrect storage supplied")
				}
				dirs = append(dirs, ws.DataDir)
				r := http.NewServeMux()
				r.HandleFunc("GET /view", func(w http.ResponseWriter, req *http.Request) {
					if ws.Database != nil {
						if _, err := ws.Database.ExecContext(req.Context(), "CREATE TABLE IF NOT EXISTS isolated(id INTEGER)"); err != nil {
							t.Error(err)
						}
					}
					if err := os.WriteFile(filepath.Join(ws.DataDir, "output"), []byte("isolated"), 0600); err != nil {
						t.Error(err)
					}
					fmt.Fprint(w, "isolated")
				})
				return r
			})
			server := httptest.NewServer(h)
			defer server.Close()
			client := routing_v1connect.NewRoutingServiceClient(server.Client(), server.URL)
			check := func(path, lease string, status int, body string) {
				t.Helper()
				req := httptest.NewRequestWithContext(t.Context(), "GET", path, nil)
				if lease != "ordinary" {
					req.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
				}
				if lease != "" && lease != "ordinary" {
					req.Header.Set(apihttp.TestLeaseHeader, lease)
				}
				res := httptest.NewRecorder()
				h.ServeHTTP(res, req)
				b, _ := io.ReadAll(res.Body)
				if res.Code != status || body != "" && string(b) != body {
					t.Fatalf("request %s/%s: %d, %q", path, lease, res.Code, b)
				}
			}
			install := func(ctx context.Context, id string) error {
				_, err := client.InstallTestPool(ctx, connect.NewRequest(&routingv1.InstallTestPoolRequest{Dsn: filepath.Join(t.TempDir(), "lease.db"), LeaseId: id}))
				return err
			}
			check("/view", "ordinary", 200, "primary")
			check("/view", "a", 503, "")
			for round := 0; round < 2; round++ {
				if err := install(t.Context(), "a"); err != nil {
					t.Fatal(err)
				}
				if err := install(t.Context(), "b"); connect.CodeOf(err) != connect.CodeAlreadyExists {
					t.Fatalf("contention: %v", err)
				}
				check("/view", "", 503, "")
				check("/view", "b", 503, "")
				check("/view", "a", 200, "isolated")
				check("/view", "a", 200, "isolated")
				check("/danger", "a", 404, "")
				check("/danger", "ordinary", 200, "primary")
				if _, err := client.ClearTestPool(t.Context(), connect.NewRequest(&routingv1.ClearTestPoolRequest{LeaseId: "a"})); err != nil {
					t.Fatal(err)
				}
				check("/view", "a", 503, "")
				if len(dirs) != round+1 {
					t.Fatal("expected one isolated graph for each lease")
				}
				if _, err := os.Stat(dirs[round]); !os.IsNotExist(err) {
					t.Fatal("lease root retained")
				}
			}
			if dirs[0] == dirs[1] {
				t.Fatal("workspace reused")
			}
			if paired {
				var tables int
				if err := db.Primary().QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='isolated'").Scan(&tables); err != nil || tables != 0 {
					t.Fatalf("primary changed: %d %v", tables, err)
				}
			}
		})
	}
}
