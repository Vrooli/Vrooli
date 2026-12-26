// Package localhttp serves HTTP directly between processes owned by one OS user.
package localhttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

const host = "owner.vrooli.local"

// BaseURL is an HTTP authority understood only by the local round tripper.
const BaseURL = "http://" + host

const roleHeader = "X-Vrooli-Local-HTTP-Role"
const browserRole = "personal-browser"

// ErrUnsupported indicates that this host lacks an owner-only socket adapter.
var ErrUnsupported = errors.New("private owner HTTP sockets are unsupported on this platform")

type ownerKey struct{}
type roleKey struct{}
type ownerConn struct{ net.Conn }

// IsOwner reports whether the request arrived on a kernel-authenticated owner
// socket. An HTTP header or a TCP loopback connection cannot set this marker.
func IsOwner(ctx context.Context) bool {
	return ctx.Value(roleKey{}) == "owner"
}

// IsPersonalBrowser reports the restricted role asserted by an authenticated
// owner process for its separately authorized local browser session.
func IsPersonalBrowser(ctx context.Context) bool { return ctx.Value(roleKey{}) == browserRole }

// Serve serves on a listener returned by Listen. The owner marker is scoped to
// requests whose connection was admitted by that listener.
func Serve(server *http.Server, listener net.Listener) error {
	server.ConnContext = func(ctx context.Context, conn net.Conn) context.Context {
		if _, ok := conn.(ownerConn); ok {
			return context.WithValue(ctx, ownerKey{}, true)
		}
		return ctx
	}
	handler := server.Handler
	if handler == nil {
		handler = http.DefaultServeMux
	}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(ownerKey{}) == nil || r.Host != host || r.URL.IsAbs() {
			http.Error(w, "Private owner connection required", http.StatusForbidden)
			return
		}
		role := "owner"
		if r.Header.Get(roleHeader) == browserRole {
			role = browserRole
		}
		r.Header.Del(roleHeader)
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), roleKey{}, role)))
	})
	return server.Serve(listener)
}

// NewTransport routes requests for BaseURL to the private socket for namespace.
// Explicit network destinations use the ordinary HTTP transport if requested.
// A missing owner listener never falls back to DNS, a proxy, or TCP.
func NewTransport(namespace string, allowNetwork bool) http.RoundTripper {
	return &ownerTransport{namespace: func() string { return namespace }, allowNetwork: allowNetwork}
}

// ScenarioNamespace identifies the owner listener of a running scenario process.
func ScenarioNamespace(scenario string) string {
	return cliutil.InstanceSlug(scenario, cliutil.OwnVariant())
}

// NewScenarioTransport selects the caller's scenario target at request time,
// honoring explicit instance flags and lifecycle variant routing.
func NewScenarioTransport(scenario string, allowNetwork bool) http.RoundTripper {
	return &ownerTransport{namespace: func() string { return cliutil.ResolveShadowTarget(scenario) }, allowNetwork: allowNetwork}
}

// NewScenarioBrowserTransport grants only the personal browser role on the
// scenario's private socket. The caller owns browser session authorization.
func NewScenarioBrowserTransport(scenario string) http.RoundTripper {
	return &ownerTransport{namespace: func() string { return cliutil.ResolveShadowTarget(scenario) }, personalBrowser: true}
}

type ownerTransport struct {
	namespace       func() string
	local           sync.Map // string to *http.Transport; idle connections are variant-scoped.
	allowNetwork    bool
	personalBrowser bool
}

func (t *ownerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if previous := req.Response; previous != nil && previous.Request != nil &&
		(strings.EqualFold(previous.Request.URL.Hostname(), host) != strings.EqualFold(req.URL.Hostname(), host)) {
		return nil, fmt.Errorf("redirect crosses the private owner HTTP boundary")
	}
	if req.URL.Host == host {
		if req.URL.Scheme != "http" || req.URL.User != nil || (req.Host != "" && req.Host != host) {
			return nil, fmt.Errorf("invalid private owner HTTP destination")
		}
		// The OS credential is the only credential needed or offered on this hop.
		request := req.Clone(req.Context())
		for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", cliutil.HeaderAgentIdentityToken, cliutil.HeaderAgentOperationToken, roleHeader} {
			request.Header.Del(name)
		}
		if t.personalBrowser {
			request.Header.Set(roleHeader, browserRole)
		}
		return t.connectionPool().RoundTrip(request)
	}
	if !t.allowNetwork || strings.EqualFold(strings.TrimSuffix(req.URL.Hostname(), "."), host) {
		return nil, fmt.Errorf("invalid private owner HTTP destination")
	}
	return http.DefaultTransport.RoundTrip(req)
}

func (t *ownerTransport) connectionPool() *http.Transport {
	namespace := t.namespace()
	if pool, ok := t.local.Load(namespace); ok {
		return pool.(*http.Transport)
	}
	pool := &http.Transport{
		IdleConnTimeout: 90 * time.Second,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != host+":80" {
				return nil, fmt.Errorf("invalid private owner HTTP destination")
			}
			return dial(ctx, namespace)
		},
	}
	actual, _ := t.local.LoadOrStore(namespace, pool)
	return actual.(*http.Transport)
}

func (t *ownerTransport) CloseIdleConnections() {
	t.local.Range(func(_, pool any) bool {
		pool.(*http.Transport).CloseIdleConnections()
		return true
	})
}
