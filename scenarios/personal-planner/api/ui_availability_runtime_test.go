package main

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	accessH "personal-planner/handlers/access"
	sharingH "personal-planner/handlers/sharing"
	"personal-planner/internal/workspaceaccess"
)

// Opening Planner's interface needs no sign-in: in the default mode an
// unidentified browser opens the installation owner's workspace, while a
// verified sign-in keeps its own, explicit credentials stay with their
// verifier, the shared viewer still asks who is viewing, and cross-site
// requests are still refused.
func TestDefaultModeOpensTheOwnersWorkspaceWithoutSignIn(t *testing.T) {
	for _, binding := range []struct {
		name     string
		bindings []authn.OwnerBinding
		owner    string
	}{
		{"unbound installation", nil, workspaceaccess.PartitionKey(personalLocalMode, "", workspaceaccess.LocalOwnerSubject)},
		{"bound installation owner", []authn.OwnerBinding{{Source: identity.SourcePersonalLocal, Subject: workspaceaccess.LocalOwnerSubject,
			CanonicalSubject: "fixture-owner", Resources: []string{workspaceaccess.Resource}}}, workspaceaccess.PartitionKey("bound", "", "fixture-owner")},
	} {
		t.Run(binding.name, func(t *testing.T) {
			signing, config := workspaceJWTConfiguration(t)
			config.OwnerBindings = binding.bindings
			root := t.TempDir()
			resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
			require.NoError(t, err)
			paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
			require.NoError(t, err)
			handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
				accessH.ModuleForMode(workspaceaccess.OwnerKey, remoteVrooliMode))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, cleanup()) })
			server := plannerServerConfiguration(remoteVrooliMode, config, handler)
			running := httptest.NewServer(authn.Middleware(*server.Authentication)(server.Handler))
			t.Cleanup(running.Close)

			post := func(path, body string, headers map[string]string) (int, string) {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, running.URL+path, strings.NewReader(body))
				require.NoError(t, err)
				req.Host = "localhost:20003"
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Connect-Protocol-Version", "1")
				for name, value := range headers {
					req.Header.Set(name, value)
				}
				response, err := running.Client().Do(req)
				require.NoError(t, err)
				defer response.Body.Close()
				payload, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				return response.StatusCode, string(payload)
			}
			browser := map[string]string{"Sec-Fetch-Site": "same-origin"}

			status, body := post(accessH.StatusPath, `{}`, browser)
			require.Equal(t, http.StatusOK, status, body)
			require.JSONEq(t, `{"mode":"remote_vrooli","session":{"workspace":"`+binding.owner+`","canSignOut":false}}`, body)
			status, body = post(workconnect.WorkServiceCreateWorkItemProcedure, `{"title":"Owner's own work"}`, browser)
			require.Equal(t, http.StatusOK, status, body)
			status, body = post(workconnect.WorkServiceListWorkItemsProcedure, `{}`, nil)
			require.Equal(t, http.StatusOK, status, body)
			require.Contains(t, body, "Owner's own work", "the UI proxy's relayed request opens the same workspace")

			// A verified sign-in keeps its principal and its own workspace.
			signedIn := map[string]string{"Authorization": "Bearer " + workspaceJWT(t, signing, "someone-signed-in", testAudience, time.Now().Add(time.Hour))}
			status, body = post(accessH.StatusPath, `{}`, signedIn)
			require.Equal(t, http.StatusOK, status, body)
			require.NotContains(t, body, binding.owner)
			status, body = post(workconnect.WorkServiceListWorkItemsProcedure, `{}`, signedIn)
			require.Equal(t, http.StatusOK, status, body)
			require.NotContains(t, body, "Owner's own work")

			for _, refused := range []struct {
				name, path string
				headers    map[string]string
				status     int
			}{
				{"rejected explicit credential", workconnect.WorkServiceListWorkItemsProcedure, map[string]string{"Authorization": "Bearer not-a-token"}, http.StatusUnauthorized},
				{"cross-site browser", workconnect.WorkServiceListWorkItemsProcedure, map[string]string{"Origin": "https://outside.example.test", "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
				{"shared viewer asks who is viewing", sharingH.ViewPath, browser, http.StatusUnauthorized},
			} {
				status, body := post(refused.path, `{}`, refused.headers)
				require.Equal(t, refused.status, status, "%s: %s", refused.name, body)
				require.NotContains(t, body, "Owner's own work", refused.name)
			}
		})
	}
}

// Forwarded identity requires verification even if a local UI relays it.
func TestUnverifiedTunnelAssertionCannotUseLocalFallback(t *testing.T) {
	root := t.TempDir()
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
		accessH.ModuleForMode(workspaceaccess.OwnerKey, remoteVrooliMode))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })
	server := plannerServerConfiguration(remoteVrooliMode, authn.Config{}, handler)
	running := httptest.NewServer(authn.Middleware(*server.Authentication)(server.Handler))
	t.Cleanup(running.Close)

	post := func(path string, headers map[string]string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, running.URL+path, strings.NewReader(`{}`))
		require.NoError(t, err)
		req.Host = "localhost:20003"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		response, err := running.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, string(payload)
	}

	tunnel := map[string]string{"Cf-Access-Jwt-Assertion": "unverified-assertion", "Sec-Fetch-Site": "same-origin"}
	for _, path := range []string{workconnect.WorkServiceListWorkItemsProcedure, workconnect.WorkServiceCreateWorkItemProcedure, livechangev1connect.ChangeFeedServiceWatchChangesProcedure} {
		status, body := post(path, tunnel)
		require.Equal(t, http.StatusUnauthorized, status, body)
	}

	withCredential := map[string]string{"Cf-Access-Jwt-Assertion": "unverified-assertion", "Authorization": "Bearer not-a-token", "Sec-Fetch-Site": "same-origin"}
	status, body := post(workconnect.WorkServiceListWorkItemsProcedure, withCredential)
	require.Equal(t, http.StatusUnauthorized, status, body)

	// Another website cannot borrow the tunnel assertion to become the owner.
	crossSite := map[string]string{"Cf-Access-Jwt-Assertion": "unverified-assertion", "Origin": "https://outside.example.test", "Sec-Fetch-Site": "cross-site"}
	status, _ = post(workconnect.WorkServiceListWorkItemsProcedure, crossSite)
	require.Equal(t, http.StatusForbidden, status)
}

// No configured provider must not turn a nonlocal anonymous caller into the
// owner. Local UI and routed CLI callers still open the installation owner's
// workspace without friction, while a remote caller needs the installation's
// verified owner sign-in for reads, writes, and the live feed.
func TestVerifiedRemoteOwnerAccessWhenNoProviderIsConfigured(t *testing.T) {
	key, keysURL := workspaceSigningFixture(t)
	const policy = `[{"source":"personal_local","subject":"personal-planner:local-owner","canonical_subject":"fixture-owner","resources":["personal-planner"]},` +
		`{"source":"scenario_authenticator","subject":"fixture-owner","canonical_subject":"fixture-owner","resources":["personal-planner"]}]`
	env := map[string]string{
		"VROOLI_SCENARIO":               workspaceaccess.Resource,
		"VROOLI_AUTH_OWNER_BINDINGS":    policy,
		"VROOLI_AUTH_SCENARIO_JWKS_URL": keysURL,
	}
	mode, config, err := plannerAccessConfiguration(func(key string) string { return env[key] })
	require.NoError(t, err)
	require.Equal(t, remoteVrooliMode, mode)
	require.NotEmpty(t, config.Providers, "the default installation still verifies explicit owner sign-in")

	root := t.TempDir()
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
		accessH.ModuleForMode(workspaceaccess.OwnerKey, mode))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })
	server := plannerServerConfiguration(mode, config, handler)
	full := authn.Middleware(*server.Authentication)(server.Handler)
	running := httptest.NewServer(full)
	t.Cleanup(running.Close)
	owner := workspaceaccess.PartitionKey("bound", "", "fixture-owner")

	postLocal := func(path, body string, headers map[string]string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, running.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Host = "localhost:20003"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		response, err := running.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, string(payload)
	}
	browser := map[string]string{"Sec-Fetch-Site": "same-origin"}
	status, body := postLocal(accessH.StatusPath, `{}`, browser)
	require.Equal(t, http.StatusOK, status, body)
	require.JSONEq(t, `{"mode":"remote_vrooli","session":{"workspace":"`+owner+`","canSignOut":false}}`, body)
	status, body = postLocal(workconnect.WorkServiceCreateWorkItemProcedure, `{"title":"Owner private work"}`, browser)
	require.Equal(t, http.StatusOK, status, body)

	remoteClient := func(remoteAddr, host string, headers map[string]string) *http.Client {
		return &http.Client{Timeout: 15 * time.Second, Transport: forwardedRemote{handler: full, remoteAddr: remoteAddr, host: host, headers: headers}}
	}
	postRemote := func(client *http.Client, host, path, body string, headers map[string]string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+host+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		response, err := client.Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, string(payload)
	}

	for _, blocked := range []struct {
		name, remoteAddr, host string
		headers                map[string]string
	}{
		{"non-loopback peer", "203.0.113.10:43210", "localhost:20003", nil},
		{"routed tunnel metadata", "127.0.0.1:43210", "planner.example.test", map[string]string{
			"X-Forwarded-Host": "planner.example.test", "X-Forwarded-For": "203.0.113.10", "Cf-Connecting-Ip": "203.0.113.10", "Sec-Fetch-Site": "same-origin",
		}},
		{"fake local forwarded on public host", "127.0.0.1:43210", "planner.example.test", map[string]string{
			"X-Forwarded-Host": "planner.example.test", "X-Forwarded-For": "127.0.0.1", "Sec-Fetch-Site": "same-origin",
		}},
		{"fake local forwarded from nonlocal peer", "203.0.113.10:43210", "localhost:20003", map[string]string{"X-Forwarded-For": "127.0.0.1"}},
		{"explicit Forwarded header", "127.0.0.1:43210", "localhost:20003", map[string]string{"Forwarded": "for=127.0.0.1"}},
	} {
		t.Run(blocked.name, func(t *testing.T) {
			client := remoteClient(blocked.remoteAddr, blocked.host, blocked.headers)
			status, body := postRemote(client, blocked.host, workconnect.WorkServiceListWorkItemsProcedure, `{}`, nil)
			require.NotEqual(t, http.StatusOK, status, body)
			require.NotContains(t, body, "Owner private work")
			status, body = postRemote(client, blocked.host, workconnect.WorkServiceCreateWorkItemProcedure, `{"title":"Injected remote work"}`, nil)
			require.NotEqual(t, http.StatusOK, status, body)
			result := liveWatch(t.Context(), livechangev1connect.NewChangeFeedServiceClient(client, "http://"+blocked.host), "", "", "")
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(result.err), "%v", result.err)
			require.Empty(t, result.cursor)
			status, body = postRemote(client, blocked.host, accessH.StatusPath, `{}`, nil)
			require.Equal(t, http.StatusOK, status, body)
			require.NotContains(t, body, owner)
			require.Contains(t, body, `"session":null`)
		})
	}

	tunnelClient := remoteClient("127.0.0.1:43210", "planner.example.test", map[string]string{
		"X-Forwarded-Host": "planner.example.test", "X-Forwarded-For": "203.0.113.10", "Cf-Connecting-Ip": "203.0.113.10", "Sec-Fetch-Site": "same-origin",
	})
	ownerToken := workspaceSignedClaims(t, key, map[string]any{
		"sub": "fixture-owner", "iss": "scenario-authenticator", "aud": "scenario-authenticator:default",
		"exp": time.Now().Add(time.Hour).Unix(), "actor_kind": "human", "roles": []string{"owner"}, "amr": []string{"pwd"},
	})
	signedIn := map[string]string{"Authorization": "Bearer " + ownerToken}
	status, body = postRemote(tunnelClient, "planner.example.test", accessH.StatusPath, `{}`, signedIn)
	require.Equal(t, http.StatusOK, status, body)
	require.JSONEq(t, `{"mode":"remote_vrooli","session":{"workspace":"`+owner+`","canSignOut":false}}`, body)
	status, body = postRemote(tunnelClient, "planner.example.test", workconnect.WorkServiceListWorkItemsProcedure, `{}`, signedIn)
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, "Owner private work")
	status, body = postRemote(tunnelClient, "planner.example.test", workconnect.WorkServiceCreateWorkItemProcedure, `{"title":"Verified remote work"}`, signedIn)
	require.Equal(t, http.StatusOK, status, body)

	status, body = postRemote(tunnelClient, "planner.example.test", workconnect.WorkServiceListWorkItemsProcedure, `{}`,
		map[string]string{"Authorization": "Bearer not-a-token"})
	require.Equal(t, http.StatusUnauthorized, status, body)
	require.NotContains(t, body, "Owner private work")
}

type forwardedRemote struct {
	handler    http.Handler
	remoteAddr string
	host       string
	headers    map[string]string
}

func (f forwardedRemote) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.RemoteAddr = f.remoteAddr
	clone.Host = f.host
	for name, value := range f.headers {
		clone.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, clone)
	return recorder.Result(), nil
}
