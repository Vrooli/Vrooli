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

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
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

// The access-protected tunnel injects a Cloudflare assertion this installation
// has no provider for, so the shared layer records "unavailable". When it is the
// only credential the assertion is inert and the owner's workspace still opens
// (the secure tunnel delivers the operator); a real credential or a cross-site
// caller is still refused.
func TestTunnelAssertionIsInertWithoutAProvider(t *testing.T) {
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

	owner := workspaceaccess.PartitionKey(personalLocalMode, "", workspaceaccess.LocalOwnerSubject)
	tunnel := map[string]string{"Cf-Access-Jwt-Assertion": "inert-tunnel-assertion", "Sec-Fetch-Site": "same-origin"}
	status, body := post(accessH.StatusPath, tunnel)
	require.Equal(t, http.StatusOK, status, body)
	require.JSONEq(t, `{"mode":"remote_vrooli","session":{"workspace":"`+owner+`","canSignOut":false}}`, body)

	// A credential this service does understand is not inert: it is refused.
	withCredential := map[string]string{"Cf-Access-Jwt-Assertion": "inert-tunnel-assertion", "Authorization": "Bearer not-a-token", "Sec-Fetch-Site": "same-origin"}
	status, body = post(workconnect.WorkServiceListWorkItemsProcedure, withCredential)
	require.Equal(t, http.StatusUnauthorized, status, body)

	// Another website cannot borrow the tunnel assertion to become the owner.
	crossSite := map[string]string{"Cf-Access-Jwt-Assertion": "inert-tunnel-assertion", "Origin": "https://outside.example.test", "Sec-Fetch-Site": "cross-site"}
	status, _ = post(workconnect.WorkServiceListWorkItemsProcedure, crossSite)
	require.Equal(t, http.StatusForbidden, status)
}
