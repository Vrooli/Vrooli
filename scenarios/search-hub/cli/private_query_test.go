//go:build linux || darwin

package main

import (
	"context"
	"crypto/rand"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"
)

type ownerQueryFixture struct {
	routingconnect.UnimplementedRoutingServiceHandler
	calls atomic.Int32
}

func (f *ownerQueryFixture) Query(ctx context.Context, req *connect.Request[routingv1.QueryRequest]) (*connect.Response[routingv1.QueryResponse], error) {
	if !localhttp.IsOwner(ctx) || req.Header().Get("Authorization") != "" || req.Msg.GetGroup() != "source-ledger" {
		return nil, connect.NewError(connect.CodePermissionDenied, os.ErrPermission)
	}
	f.calls.Add(1)
	return connect.NewResponse(&routingv1.QueryResponse{CorporaSearched: []string{"source-ledger.scopes"}}), nil
}

func TestCLIQueryUsesExplicitOwnerIngress(t *testing.T) {
	t.Setenv("SEARCH_HUB_CONFIG_DIR", t.TempDir())
	t.Setenv("SEARCH_HUB_API_TOKEN", "localhttp-strips-this-fixture-bearer")
	variant := "cli-" + strings.ToLower(rand.Text())
	listener, err := localhttp.Listen(cliutil.InstanceSlug(appName, variant))
	require.NoError(t, err)
	t.Cleanup(func() { cliutil.SetInstanceOverride(appName, "") })
	fixture := &ownerQueryFixture{}
	path, routes := routingconnect.NewRoutingServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, routes)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		require.True(t, localhttp.IsOwner(r.Context()))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"healthy","service":"search-hub"}`))
	})
	server := &http.Server{Handler: mux}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		require.ErrorIs(t, <-done, http.ErrServerClosed)
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
	app, err := NewApp()
	require.NoError(t, err)
	require.NoError(t, app.Run([]string{"--instance", variant, "--api-base", localhttp.BaseURL, "query", "prior decision", "--group", "source-ledger", "--json"}))
	require.Equal(t, int32(1), fixture.calls.Load())
}
