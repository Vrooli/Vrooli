// Loaded into Web Console's api package by replay.py through a Go overlay.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/servicetoken"
	"web-console/internal/sessionstore"
)

type atlasTransport func(*http.Request) (*http.Response, error)

func (f atlasTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAtlasHandoff(t *testing.T) {
	var cases map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(os.Getenv("ATLAS_CASES")), &cases))
	var current deviceTargetDecision
	require.NoError(t, json.Unmarshal(cases["current"], &current))
	meta := sessionstore.Metadata{ID: "workspace-session", Owner: "device-owner",
		Status: sessionstore.StatusLive, NativeThreadID: "native-thread"}
	role := webConsoleBrowserPaneRole
	tokens := role.NewTokens("web-console", func(context.Context) (string, error) {
		return "fixture", nil
	}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture", ExpiresAt: time.Now().Add(time.Hour),
			Subject: role.Principal("web-console"), Audience: role.Audience, Scopes: []string{role.Scope}}, nil
	}))
	path := deviceTargetsPath + "/" + current.TargetID + "/share"
	for name, body := range cases {
		calls := 0
		resolver := &webConsoleBrowserPaneReceiptResolver{
			store: browserPaneTestSessionStore{meta: meta}, tokens: tokens,
			resolve: func(context.Context) (string, error) { return "https://authority.invalid", nil },
			client: &http.Client{Transport: atlasTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "POST", r.Method)
				require.Equal(t, "/api/v1/device/targets/authorize", r.URL.Path)
				var selection map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&selection))
				require.Equal(t, current.TargetID, selection["target_id"])
				require.Equal(t, meta.NativeThreadID, selection["thread_id"])
				w := httptest.NewRecorder()
				_, _ = w.Write(body)
				return w.Result(), nil
			})},
		}
		var forwarded []string
		proxy := &deviceTargetsProxy{
			authorizeTurn: resolver.authorizeDeviceTargetHandoff,
			resolve:       func(context.Context) (string, error) { return "https://provider.invalid", nil },
			client: &http.Client{Transport: atlasTransport(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, path, r.URL.Path)
				var handoff struct{ Decision json.RawMessage }
				require.NoError(t, json.NewDecoder(r.Body).Decode(&handoff))
				require.JSONEq(t, string(cases["current"]), string(handoff.Decision))
				forwarded = append(forwarded, "original five fields")
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.WriteString(`{"driver":"agent"}`)
				return w.Result(), nil
			})},
		}
		router := mux.NewRouter()
		proxy.mount(router)
		req := httptest.NewRequest("POST", "https://console.invalid"+path,
			strings.NewReader(`{"web_console_session_id":"workspace-session","control_id":"ab967740-f3bc-4e3e-aa26-7f642b9938f1"}`))
		req.Header.Set("Origin", "https://console.invalid")
		ctx := identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman,
			Source: identity.SourcePersonalLocal, Subject: meta.Owner, Verified: true, Scopes: []string{"web-console:write"}})
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req.WithContext(ctx))
		require.Equal(t, 1, calls)
		require.NotContains(t, result.Body.String(), current.GrantReceipt)
		summary, err := json.Marshal(map[string]any{"case": name, "status": result.Code, "relays": forwarded})
		require.NoError(t, err)
		t.Logf("ATLAS %s", summary)
	}
}
