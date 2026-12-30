package operator

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
)

func TestStudioAdmission(t *testing.T) {
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil)
		r.Host, r.RemoteAddr = "127.0.0.1:12345", "[::1]:1234"
		r.Header.Set("X-Forwarded-Host", "localhost:4444")
		r.Header.Set("X-Surface-Client", "studio")
		r.Header.Set("Origin", "http://localhost:4444")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		return r
	}
	_, ok := Authorize(request())
	require.False(t, ok)
	for name, mutate := range map[string]func(*http.Request){
		"remote":         func(r *http.Request) { r.RemoteAddr = "192.0.2.1:12" },
		"rebind":         func(r *http.Request) { r.Host = "example.invalid:4444" },
		"cross origin":   func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:12345") },
		"origin absent":  func(r *http.Request) { r.Header.Del("Origin") },
		"public proxy":   func(r *http.Request) { r.Header.Set("X-Forwarded-Host", "other.test") },
		"chained proxy":  func(r *http.Request) { r.Header.Add("X-Forwarded-Host", "localhost:4444") },
		"no proxy":       func(r *http.Request) { r.Header.Del("X-Forwarded-Host") },
		"agent":          func(r *http.Request) { r.Header.Set("X-Agent-Identity-Token", "invalid") },
		"forged owner":   func(r *http.Request) { r.Header.Set("X-Device-Target-Owner", "other") },
		"bad auth":       func(r *http.Request) { r.Header.Set("Authorization", "Bearer invalid") },
		"cookie":         func(r *http.Request) { r.Header.Set("Cookie", "vrooli_access_token=invalid") },
		"forwarded peer": func(r *http.Request) { r.Header.Set("X-Forwarded-For", "192.0.2.2") },
		"no browser":     func(r *http.Request) { r.Header.Del("Sec-Fetch-Site") },
	} {
		t.Run(name, func(t *testing.T) {
			r := request()
			mutate(r)
			_, ok := Authorize(r)
			require.False(t, ok)
		})
	}
}

func TestOnlyIndependentHumanWithRequiredScope(t *testing.T) { // [REQ:DVC-P0-019]
	user := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "alice", Scopes: []string{"device-control:read"}}
	request := func(p identity.Principal, method string, allow bool) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/surfaces", nil)
		owner, ok := Authorize(r.WithContext(identity.WithPrincipal(r.Context(), p)))
		require.Equal(t, allow, ok)
		if allow {
			require.Equal(t, key("alice"), owner)
		}
	}
	request(user, http.MethodGet, true)
	request(user, http.MethodPost, false)
	user.Scopes = []string{"device-control:write"}
	request(user, http.MethodPost, true)
	user.Kind = identity.ActorAgent
	request(user, http.MethodPost, false)
	user.Kind = identity.ActorService
	request(user, http.MethodPost, false)
	user.Kind = identity.ActorHuman
	user.ExpiresAt = time.Now().Add(-time.Second)
	request(user, http.MethodPost, false)
}

func TestAuthorizeReadTreatsConnectPostAsRead(t *testing.T) {
	user := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "alice", Scopes: []string{"device-control:read"}}
	r := httptest.NewRequest(http.MethodPost, "/vrooli.live_change.v1.ChangeFeedService/WatchChanges", nil)
	r = r.WithContext(identity.WithPrincipal(r.Context(), user))
	_, ok := Authorize(r)
	require.False(t, ok, "a Connect POST defaults to write authority")
	_, ok = AuthorizeRead(r)
	require.True(t, ok, "a declared read procedure keeps read authority over POST")
}

func TestOwnerSocketAndBrowserRoleResolveSameWorkspace(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("owner sockets unavailable")
	}
	namespace := "surface-test-" + uuid.NewString()
	listener, err := localhttp.Listen(namespace)
	require.NoError(t, err)
	server := &http.Server{Handler: Open(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		owner, ok := Authorize(r)
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Workspace", owner)
		w.WriteHeader(http.StatusNoContent)
	}))}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		require.NoError(t, server.Shutdown(context.Background()))
		require.ErrorIs(t, <-done, http.ErrServerClosed)
	})
	for i, transport := range []http.RoundTripper{localhttp.NewTransport(namespace, false), localhttp.NewScenarioBrowserTransport(namespace)} {
		client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, localhttp.BaseURL+"/api/v1/surfaces", nil)
		require.NoError(t, err)
		if i == 1 {
			// The desktop proxy verifies its window origin before switching to IPC.
			// That origin belongs to the renderer, never to the socket authority.
			request.Header.Set("Origin", "http://127.0.0.1:23645")
			request.Header.Set("Sec-Fetch-Site", "same-origin")
		}
		response, err := client.Do(request)
		require.NoError(t, err)
		response.Body.Close()
		client.CloseIdleConnections()
		require.Equal(t, http.StatusNoContent, response.StatusCode)
		require.Equal(t, key("device-control:local-owner"), response.Header.Get("Workspace"))
	}
}

func TestWithDeadlineKeepsTheEarlierOwnerOrRequestLimit(t *testing.T) {
	now := time.Now()
	ctx, abort := context.WithDeadline(t.Context(), now.Add(time.Minute))
	defer abort()
	for _, expiry := range []time.Time{{}, now.Add(30 * time.Second), now.Add(2 * time.Minute), now.Add(-time.Second)} {
		principal := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "alice", ExpiresAt: expiry}
		req := httptest.NewRequestWithContext(identity.WithPrincipal(ctx, principal), "GET", "/api/v1/surfaces/guest/h264-stream", nil)
		scoped, cancel := WithDeadline(req)
		want := now.Add(time.Minute)
		if !expiry.IsZero() && expiry.Before(want) {
			want = expiry
		}
		actual, ok := scoped.Context().Deadline()
		require.True(t, ok)
		require.Equal(t, want, actual)
		if want.Before(now) {
			require.ErrorIs(t, scoped.Context().Err(), context.DeadlineExceeded)
		}
		cancel()
		require.NoError(t, ctx.Err())
	}
}
