//go:build linux || darwin || windows

package main

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	filesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files"
	filesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files/filesv1connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopes "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
)

type privateScopesFixture struct {
	scopes.UnimplementedScopesServiceHandler
	calls atomic.Int32
}

func (fixture *privateScopesFixture) ListScopes(context.Context, *connect.Request[scopesv1.ListScopesRequest]) (*connect.Response[scopesv1.ListScopesResponse], error) {
	fixture.calls.Add(1)
	return connect.NewResponse(&scopesv1.ListScopesResponse{}), nil
}

func TestNormalCLIUsesPrivateIngressForHealthAndConnect(t *testing.T) {
	for _, key := range []string{"SOURCE_LEDGER_API_BASE", "SOURCE_LEDGER_API_URL", "SOURCE_LEDGER_API_PORT", "API_BASE_URL", "VITE_API_BASE_URL"} {
		t.Setenv(key, "")
	}
	t.Setenv("SOURCE_LEDGER_CONFIG_DIR", t.TempDir())
	t.Setenv("SOURCE_LEDGER_API_TOKEN", "fixture-nonlocal-token")
	variant := "cli-fixture-" + strings.ToLower(rand.Text())
	listener, err := localhttp.Listen(cliutil.InstanceSlug(appName, variant))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cliutil.SetInstanceOverride(appName, "") })
	var healthCalls atomic.Int32
	fixture := &privateScopesFixture{}
	path, handler := scopes.NewScopesServiceHandler(fixture)
	routes := http.NewServeMux()
	routes.Handle(path, handler)
	var checked, raw atomic.Bool
	routes.Handle(filesconnect.FilesServiceCheckCitationsProcedure, connect.NewUnaryHandler(filesconnect.FilesServiceCheckCitationsProcedure, func(ctx context.Context, req *connect.Request[filesv1.CheckCitationsRequest]) (*connect.Response[filesv1.CheckCitationsResponse], error) {
		checked.Store(req.Msg.Corpus == "research" && len(req.Msg.Citations) == 1 && req.Msg.Citations[0].Path == "topics/demo/a.md" && req.Msg.Citations[0].Revision == "version1")
		return connect.NewResponse(&filesv1.CheckCitationsResponse{}), nil
	}))
	routes.Handle(filesconnect.FilesServiceSearchProcedure, connect.NewUnaryHandler(filesconnect.FilesServiceSearchProcedure, func(ctx context.Context, req *connect.Request[filesv1.SearchRequest]) (*connect.Response[filesv1.SearchResponse], error) {
		raw.Store(req.Msg.IncludeRaw)
		return connect.NewResponse(&filesv1.SearchResponse{}), nil
	}))
	routes.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		healthCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"healthy","service":"source-ledger"}`)
	})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localhttp.IsOwner(r.Context()) || r.Header.Get("Authorization") != "" {
			t.Error("local CLI did not use the private OS credential")
		}
		routes.ServeHTTP(w, r)
	})}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--instance", variant, "scopes", "list", "--json"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"search", "decision", "--include-raw", "--json"}, {"check", "topics/demo/a.md", "version1", "--json"}} {
		app, err := NewApp()
		if err != nil {
			t.Fatal(err)
		}
		if err = app.Run(append([]string{"--instance", variant, "files"}, args...)); err != nil {
			t.Fatal(err)
		}
	}
	if !raw.Load() || !checked.Load() {
		t.Fatalf("missing raw=%v or citation check=%v", raw.Load(), checked.Load())
	}
	if healthCalls.Load() == 0 || fixture.calls.Load() != 1 {
		t.Fatalf("private CLI calls health=%d, Connect=%d", healthCalls.Load(), fixture.calls.Load())
	}
}
