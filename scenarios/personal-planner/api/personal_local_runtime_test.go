package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	accessH "personal-planner/handlers/access"
	"personal-planner/internal/workspaceaccess"
)

func TestPersonalLocalIngressUsesOneExistingOwner(t *testing.T) {
	for _, binding := range []struct {
		name   string
		policy string
		key    string
	}{
		{"fixed local owner", "", workspaceaccess.PartitionKey(personalLocalMode, "", workspaceaccess.LocalOwnerSubject)},
		{"existing installation binding", `[{"source":"personal_local","subject":"personal-planner:local-owner","canonical_subject":"fixture-owner","resources":["personal-planner"]}]`, workspaceaccess.PartitionKey("bound", "", "fixture-owner")},
	} {
		t.Run(binding.name, func(t *testing.T) {
			env := map[string]string{
				"VROOLI_AUTH_MODE": personalLocalMode, "VROOLI_AUTH_PROVIDERS": "cloudflare_access",
				"VROOLI_SCENARIO": workspaceaccess.Resource, "VROOLI_AUTH_OWNER_BINDINGS": binding.policy,
			}
			mode, authConfig, err := plannerAccessConfiguration(func(key string) string { return env[key] })
			require.NoError(t, err)
			require.Equal(t, personalLocalMode, mode)
			require.Empty(t, authConfig.Providers)

			root := t.TempDir()
			resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
			require.NoError(t, err)
			paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
			require.NoError(t, err)
			handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
				accessH.ModuleForMode(workspaceaccess.OwnerKey, mode))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, cleanup()) })
			config := plannerServerConfiguration(mode, authConfig, handler)
			require.Equal(t, "127.0.0.1", config.BindAddress)
			server := httptest.NewServer(authn.Middleware(*config.Authentication)(config.Handler))
			t.Cleanup(server.Close)

			post := func(path, body, host string, headers http.Header) (int, string) {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, strings.NewReader(body))
				require.NoError(t, err)
				req.Host = host
				if headers != nil {
					req.Header = headers.Clone()
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Connect-Protocol-Version", "1")
				response, err := server.Client().Do(req)
				require.NoError(t, err)
				defer response.Body.Close()
				require.Empty(t, response.Cookies())
				payload, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				return response.StatusCode, string(payload)
			}
			status, body := post(accessH.StatusPath, `{}`, "", nil)
			require.Equal(t, http.StatusOK, status, body)
			require.JSONEq(t, `{"mode":"personal_local","session":{"workspace":"`+binding.key+`","canSignOut":false}}`, body)
			status, body = post(workconnect.WorkServiceCreateWorkItemProcedure, `{"title":"One local work item"}`, "localhost:20003", nil)
			require.Equal(t, http.StatusOK, status, body)

			portal := http.Header{"X-Forwarded-Host": {"192.168.1.173:24965"}}
			status, body = post(accessH.StatusPath, `{}`, "", portal)
			require.Equal(t, http.StatusOK, status, body)
			require.JSONEq(t, `{"mode":"personal_local","session":{"workspace":"`+binding.key+`","canSignOut":false}}`, body)
			portal.Set("Authorization", "Bearer unused-fixture-credential")
			status, body = post(workconnect.WorkServiceListWorkItemsProcedure, `{}`, "", portal)
			require.Equal(t, http.StatusOK, status, body)
			require.Contains(t, body, "One local work item")
			portal.Set(workspaceaccess.WorkspaceHeader, strings.Repeat("0", 64))
			status, body = post(workconnect.WorkServiceListWorkItemsProcedure, `{}`, "", portal)
			require.Equal(t, http.StatusUnauthorized, status, body)

			for _, blocked := range []struct {
				name, host string
				headers    http.Header
			}{
				{"public direct host", "planner.example.test", nil},
				{"public forwarded host", "", http.Header{"X-Forwarded-Host": {"portal.example.test"}}},
				{"public host with local hint", "planner.example.test", portal},
				{"ambiguous forwarded chain", "", http.Header{"X-Forwarded-Host": {"192.168.1.173:24965, portal.example.test"}}},
				{"duplicate forwarded hosts", "", http.Header{"X-Forwarded-Host": {"192.168.1.173:24965", "portal.example.test"}}},
				{"external forwarded peer", "", http.Header{"X-Forwarded-For": {"203.0.113.42"}}},
				{"host rewritten at CDN", "", http.Header{"Cf-Ray": {"fixture-advertised-edge"}, "X-Forwarded-Host": {"localhost"}}},
				{"cross-origin browser", "", http.Header{"Origin": {"https://outside.example.test"}, "Sec-Fetch-Site": {"cross-site"}}},
			} {
				t.Run(blocked.name, func(t *testing.T) {
					status, body := post(workconnect.WorkServiceListWorkItemsProcedure, `{}`, blocked.host, blocked.headers)
					require.Equal(t, http.StatusForbidden, status, body)
					require.NotContains(t, body, "One local work item")
				})
			}
		})
	}
}

func TestPlannerDeclaredLocalModeAndProtectedAlternatives(t *testing.T) {
	configBytes, err := os.ReadFile("../.vrooli/service.json")
	require.NoError(t, err)
	var manifest struct {
		Authentication struct {
			Profile     string `json:"profile"`
			DefaultMode string `json:"default_mode"`
		} `json:"authentication"`
	}
	require.NoError(t, json.Unmarshal(configBytes, &manifest))
	require.Equal(t, "none", manifest.Authentication.Profile)
	require.Equal(t, "remote_vrooli", manifest.Authentication.DefaultMode)
	for _, mode := range []string{"", "remote_vrooli", "local_multi_user"} {
		selected, config, err := plannerAccessConfiguration(func(key string) string {
			if key == "VROOLI_AUTH_MODE" {
				return mode
			}
			return ""
		})
		require.NoError(t, err)
		require.NotEqual(t, personalLocalMode, selected)
		handler := plannerServerConfiguration(selected, config, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key, err := workspaceaccess.OwnerKey(r.Context())
			if err != nil {
				require.ErrorIs(t, err, workspaceaccess.ErrUnauthenticated)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			require.Equal(t, workspaceaccess.InstallationOwnerKey(nil), key)
			w.WriteHeader(http.StatusNoContent)
		}))
		serve := func(remoteAddr string, headers map[string]string) int {
			req := httptest.NewRequest(http.MethodPost, "http://localhost/", nil)
			if remoteAddr != "" {
				req.RemoteAddr = remoteAddr
			}
			for name, value := range headers {
				req.Header.Set(name, value)
			}
			response := httptest.NewRecorder()
			authn.Middleware(*handler.Authentication)(handler.Handler).ServeHTTP(response, req)
			return response.Code
		}
		// A forged local-socket role is an explicit claim, never the owner.
		require.Equal(t, http.StatusUnauthorized, serve("127.0.0.1:43210", map[string]string{"X-Vrooli-Local-HTTP-Role": "personal-browser"}), mode)
		if selected == localMultiUserMode {
			// The explicit opt-in to restrictive access keeps its providers and
			// refuses an unidentified caller even at this computer.
			require.NotEmpty(t, config.Providers)
			require.Equal(t, http.StatusUnauthorized, serve("127.0.0.1:43210", nil), mode)
		} else {
			// An installation with no declared provider trusts this computer: its
			// owner interface opens without friction, while a nonlocal anonymous
			// caller receives no workspace. The owner sign-in provider remains
			// available for explicit verified access.
			require.NotEmpty(t, config.Providers)
			require.Equal(t, http.StatusNoContent, serve("127.0.0.1:43210", nil), mode)
			require.Equal(t, http.StatusUnauthorized, serve("203.0.113.10:43210", nil), mode)
		}
	}
}

func TestPersonalLocalRequiresLoopbackUpstream(t *testing.T) {
	handler := workspaceaccess.PersonalWorkspace(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := identity.PrincipalFromContext(r.Context())
		require.Equal(t, workspaceaccess.LocalOwnerSubject, p.OwnerSubject())
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Host = "127.0.0.1:16000"
	req.RemoteAddr = "192.168.1.20:15000"
	req.Header.Set("X-Forwarded-Host", "192.168.1.173:24965")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	require.Equal(t, http.StatusForbidden, response.Code)
}
