package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func TestBrowserTargetProxyDelegatesOnlyVerifiedOwner(t *testing.T) {
	target := "91a62783-2737-4042-9bb3-205a0108d502"
	path := browserTargetsPath + "/" + target + "/claim"
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte("human-owner")))
	calls := make(chan *http.Request, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.Clone(context.Background())
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "backend-private=test")
		_, _ = fmt.Fprint(w, `{"id":"`+target+`","lease_id":"granted-lease"}`)
	}))
	defer upstream.Close()
	proxy := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return upstream.URL, nil },
		client:  upstream.Client(),
	}
	for _, tc := range []struct {
		name   string
		kind   identity.ActorKind
		scope  string
		origin string
		id     string
		want   int
	}{
		{"anonymous", "", "", "http://local.test", target, http.StatusForbidden},
		{"agent", identity.ActorAgent, "web-console:write", "http://local.test", target, http.StatusForbidden},
		{"read only", identity.ActorHuman, "web-console:read", "http://local.test", target, http.StatusForbidden},
		{"missing origin", identity.ActorHuman, "web-console:write", "", target, http.StatusForbidden},
		{"other origin", identity.ActorHuman, "web-console:write", "https://other.test", target, http.StatusForbidden},
		{"invalid target", identity.ActorHuman, "web-console:write", "http://local.test", "bad-id", http.StatusBadRequest},
		{"owner", identity.ActorHuman, "web-console:write", "http://local.test", target, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://local.test"+path, strings.NewReader(""))
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Authorization", "Bearer browser-token")
			req.Header.Set("X-Browser-Target-Owner", "caller-value")
			req.Header.Set(browserTargetLeaseHeader, "owned-lease")
			if tc.kind != "" {
				req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
					Kind: tc.kind, Subject: "human-owner", Source: identity.SourcePersonalLocal, Verified: true, Scopes: []string{tc.scope},
				}))
			}
			req = mux.SetURLVars(req, map[string]string{"target": tc.id})
			res := httptest.NewRecorder()
			proxy.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status %d want %d: %s", res.Code, tc.want, res.Body)
			}
			select {
			case forwarded := <-calls:
				if tc.want != http.StatusOK {
					t.Fatal("a denied request reached the provider")
				}
				if forwarded.URL.Path != path || forwarded.Header.Get("Authorization") != "" ||
					forwarded.Header.Get("X-Browser-Target-Owner") != owner || forwarded.Header.Get(browserTargetLeaseHeader) != "owned-lease" {
					t.Fatal("provider request did not preserve the authorized association")
				}
				if res.Header().Get("Set-Cookie") != "" || res.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("provider response headers were not isolated")
				}
			default:
				if tc.want == http.StatusOK {
					t.Fatal("authorized request did not reach the provider")
				}
			}
		})
	}
}

func TestBrowserSessionProfileProxyUsesVerifiedWorkspaceOwner(t *testing.T) {
	profileID := uuid.NewString()
	var forwarded atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		if r.Header.Get("X-Browser-Target-Owner") != fmt.Sprintf("%x", sha256.Sum256([]byte("profile-owner"))) ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("profile request did not carry exactly the verified owner scope")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET " + browserTargetsPath + "/profiles":
			_, _ = fmt.Fprintf(w, `{"profiles":[{"id":%q,"name":"Research"}]}`, profileID)
		case "POST " + browserTargetsPath:
			var body struct {
				SourceID string `json:"session_profile_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SourceID != profileID ||
				r.Header.Get("Idempotency-Key") != "saved-browser-request" {
				t.Error("profile selection or idempotency receipt was lost")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprint(w, `{"session_profile_name":"Research"}`)
		default:
			t.Errorf("unexpected provider route %s %s", r.Method, r.URL.Path)
		}
	}))
	defer upstream.Close()
	proxy := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return upstream.URL, nil },
		client:  upstream.Client(),
	}
	router := mux.NewRouter()
	proxy.mount(router)
	call := func(method, path, fetchSite, scope, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://local.test"+path, strings.NewReader(body))
		req.Header.Set("X-Browser-Target-Owner", "spoofed-owner")
		req.Header.Set("Cookie", "caller=test")
		req.Header.Set("Authorization", "Bearer browser-token")
		req.Header.Set("Origin", "http://local.test")
		req.Header.Set("Sec-Fetch-Site", fetchSite)
		req.Header.Set("Idempotency-Key", "saved-browser-request")
		if scope != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: "profile-owner", Source: identity.SourcePersonalLocal,
				Verified: true, Scopes: []string{scope},
			}))
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	index := browserTargetsPath + "/profiles"
	body := fmt.Sprintf(`{"session_profile_id":%q}`, profileID)
	if res := call(http.MethodGet, index, "same-origin", "", ""); res.Code != http.StatusForbidden {
		t.Fatalf("anonymous profile read returned %d", res.Code)
	}
	if res := call(http.MethodGet, index, "cross-site", "web-console:read", ""); res.Code != http.StatusForbidden {
		t.Fatalf("cross-site profile read returned %d", res.Code)
	}
	if res := call(http.MethodPost, browserTargetsPath, "same-origin", "web-console:read", body); res.Code != http.StatusForbidden {
		t.Fatalf("profile creation with read access returned %d", res.Code)
	}
	if forwarded.Load() != 0 {
		t.Fatal("a denied profile request reached Device Control")
	}
	if res := call(http.MethodGet, index, "same-origin", "web-console:read", ""); res.Code != http.StatusOK ||
		res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Body.String(), profileID) {
		t.Fatalf("profile index returned %d: %s", res.Code, res.Body)
	}
	if res := call(http.MethodPost, browserTargetsPath, "same-origin", "web-console:write", body); res.Code != http.StatusCreated ||
		!strings.Contains(res.Body.String(), `"session_profile_name":"Research"`) {
		t.Fatalf("profile creation returned %d: %s", res.Code, res.Body)
	}
}

func TestBrowserTargetProxyComposesPrivateHandoffDecision(t *testing.T) {
	target, runID := uuid.New(), uuid.New()
	var calls int
	bas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var handoff browserTargetOwnerHandoff
		if err := json.NewDecoder(r.Body).Decode(&handoff); err != nil {
			t.Error(err)
		}
		if handoff.ControlID != "current-turn" || handoff.Decision == nil || handoff.Decision.TargetID != target ||
			handoff.Decision.RunID != runID || handoff.Decision.GrantReceipt != "private-run-grant" {
			t.Error("Device Control did not receive the exact private authority decision")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"driver":"agent","control_id":"new-turn"}`)
	}))
	defer bas.Close()
	proxy := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return bas.URL, nil },
		client:  bas.Client(),
		authorizeHandoff: func(_ context.Context, id uuid.UUID, selected browserTargetHandoffSelection) (browserTargetDecision, error) {
			calls++
			if id != target || selected.SessionID != "owned-conversation" {
				return browserTargetDecision{}, fmt.Errorf("wrong conversation or target")
			}
			return browserTargetDecision{
				TargetID: target, RunID: runID, GrantReceipt: "private-run-grant", ExpiresAt: time.Now().Add(time.Minute),
			}, nil
		},
	}
	call := func(body string) *httptest.ResponseRecorder {
		path := browserTargetsPath + "/" + target.String() + "/share"
		req := httptest.NewRequest(http.MethodPost, "http://local.test"+path, strings.NewReader(body))
		req.Header.Set("Origin", "http://local.test")
		req = mux.SetURLVars(req, map[string]string{"target": target.String()})
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourcePersonalLocal,
			Verified: true, Scopes: []string{"web-console:write"},
		}))
		recorder := httptest.NewRecorder()
		proxy.ServeHTTP(recorder, req)
		return recorder
	}
	if result := call(`{"control_id":"current-turn","web_console_session_id":"owned-conversation","decision":{}}`); result.Code != http.StatusBadRequest || calls != 0 {
		t.Fatal("client-supplied decision reached the authority")
	}
	if result := call(`{"control_id":"current-turn","web_console_session_id":"foreign-conversation"}`); result.Code != http.StatusForbidden {
		t.Fatal("foreign conversation accepted")
	}
	result := call(`{"control_id":"current-turn","web_console_session_id":"owned-conversation"}`)
	if result.Code != http.StatusOK || strings.Contains(result.Body.String(), "private-run-grant") {
		t.Fatalf("handoff response failed or disclosed grant: code=%d", result.Code)
	}
}

func TestBrowserTargetProxyGuardsHistoryImages(t *testing.T) {
	targetID, checkpointID := uuid.NewString(), uuid.NewString()
	history := browserTargetsPath + "/" + targetID + "/history"
	var forwarded atomic.Int32
	var providerType atomic.Value
	providerType.Store("image/jpeg")
	bas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Browser-Target-Owner") != fmt.Sprintf("%x", sha256.Sum256([]byte("human-owner"))) || r.Header.Get("Cookie") != "" {
			t.Error("provider request did not carry the scoped owner identity")
		}
		w.Header().Set("Set-Cookie", "private=test")
		w.Header().Set("Cache-Control", "public")
		switch r.URL.Path {
		case history:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"checkpoints":[]}`)
		case history + "/" + checkpointID:
			w.Header().Set("Content-Type", providerType.Load().(string))
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff})
		default:
			t.Errorf("unexpected provider route %s", r.URL.Path)
		}
	}))
	defer bas.Close()
	proxy := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return bas.URL, nil },
		client:  bas.Client(),
	}
	call := func(suffix string, human bool, fetchSite string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://local.test"+history+suffix, nil)
		req.Header.Set("Cookie", "session=caller")
		req.Header.Set("Sec-Fetch-Site", fetchSite)
		req = mux.SetURLVars(req, map[string]string{"target": targetID, "checkpoint": strings.TrimPrefix(suffix, "/")})
		if human {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: "human-owner", Source: identity.SourcePersonalLocal,
				Verified: true, Scopes: []string{"web-console:read"},
			}))
		}
		res := httptest.NewRecorder()
		proxy.ServeHTTP(res, req)
		return res
	}
	for _, tc := range []struct {
		suffix, fetchSite string
		human             bool
		want              int
	}{
		{"/" + checkpointID, "same-origin", false, http.StatusForbidden},
		{"/" + checkpointID, "cross-site", true, http.StatusForbidden},
		{"/invalid-id", "same-origin", true, http.StatusBadRequest},
	} {
		if res := call(tc.suffix, tc.human, tc.fetchSite); res.Code != tc.want || forwarded.Load() != 0 {
			t.Fatalf("denied history request returned %d, want %d, provider calls %d", res.Code, tc.want, forwarded.Load())
		}
	}
	if res := call("", true, "same-origin"); res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("history index returned %d", res.Code)
	}
	if res := call("/"+checkpointID, true, "same-origin"); res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/jpeg" ||
		res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("X-Content-Type-Options") != "nosniff" || res.Header().Get("Set-Cookie") != "" {
		t.Fatalf("history image returned %d or unsafe headers", res.Code)
	}
	providerType.Store("text/html")
	if res := call("/"+checkpointID, true, "same-origin"); res.Code != http.StatusBadGateway {
		t.Fatalf("unexpected history media returned %d", res.Code)
	}
}

func TestBrowserTargetProxyRoutesViewportAndLiveFrameGeometry(t *testing.T) {
	const target = "91a62783-2737-4042-9bb3-205a0108d502"
	var staleHistory atomic.Bool
	var private atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Browser-Target-Owner") != fmt.Sprintf("%x", sha256.Sum256([]byte("human-owner"))) {
			t.Error("provider request did not carry exactly the verified owner scope")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST " + browserTargetsPath + "/" + target + "/viewport":
			var size struct{ Width, Height int }
			if err := json.NewDecoder(r.Body).Decode(&size); err != nil || size.Width != 390 || size.Height != 844 ||
				r.Header.Get(browserTargetLeaseHeader) != "active-lease" {
				t.Errorf("viewport request did not preserve the current dimensions and lease: %+v", size)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":%q}`, target)
		case "POST " + browserTargetsPath + "/" + target + "/open-address":
			var body struct {
				URL       string
				ControlID string `json:"control_id"`
				Viewport  struct{ Width, Height int }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
				body.URL != "https://fixture.test/" || body.ControlID != "current-control" ||
				body.Viewport.Width != 390 || body.Viewport.Height != 844 ||
				r.Header.Get(browserTargetLeaseHeader) != "active-lease" {
				t.Errorf("open address request lost its target scope or operation: %+v", body)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":%q,"driver":"human","lease_id":"active-lease","viewport":{"width":390,"height":844}}`, target)
		case "GET " + browserTargetsPath + "/" + target + "/navigation-history":
			if staleHistory.Load() {
				w.WriteHeader(http.StatusConflict)
				_, _ = fmt.Fprint(w, `{"error":"history_extension_outdated","details":"private-provider-detail"}`)
				return
			}
			if r.Header.Get(browserTargetLeaseHeader) != "active-lease" {
				t.Error("missing history lease")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"entries":[{"id":"123","title":"Earlier","url":"https://fixture.test/"}],"currentIndex":0}`)
		case "POST " + browserTargetsPath + "/" + target + "/extension-action":
			var action map[string]string
			if r.Header.Get(browserTargetLeaseHeader) != "active-lease" || json.NewDecoder(r.Body).Decode(&action) != nil || action["extension_id"] != "fixture" || action["action"] != "open_popup" {
				t.Error("missing extension action or lease")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"result":{"opened":true}}`)
		case "POST " + browserTargetsPath + "/" + target + "/navigate":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = fmt.Fprint(w, `{"error":"navigation_unavailable","details":"private-provider-detail"}`)
		case "GET " + browserTargetsPath + "/" + target + "/frame":
			if private.Load() {
				w.Header().Set("ETag", "private")
				http.Error(w, "private page details", http.StatusLocked)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("X-Browser-Frame-Width", "390")
			w.Header().Set("X-Browser-Frame-Height", "844")
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	proxy := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return upstream.URL, nil },
		client:  upstream.Client(),
	}
	router := mux.NewRouter()
	proxy.mount(router)
	request := func(method, action, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://local.test"+browserTargetsPath+"/"+target+"/"+action, strings.NewReader(body))
		req.Header.Set("Origin", "http://local.test")
		req.Header.Set("Authorization", "Bearer frontend-token-must-not-be-forwarded")
		req.Header.Set(browserTargetLeaseHeader, "active-lease")
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "human-owner", Source: identity.SourcePersonalLocal, Verified: true,
			Scopes: []string{"web-console:read", "web-console:write"},
		}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	if resp := request(http.MethodPost, "viewport", `{"width":390,"height":844}`); resp.Code != http.StatusOK {
		t.Fatalf("viewport returned %d: %s", resp.Code, resp.Body)
	}
	if resp := request(http.MethodPost, "open-address", `{"url":"https://fixture.test/","control_id":"current-control","viewport":{"width":390,"height":844}}`); resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"lease_id":"active-lease"`) ||
		!strings.Contains(resp.Body.String(), `"viewport":{"width":390,"height":844}`) {
		t.Fatalf("open address returned %d: %s", resp.Code, resp.Body)
	}
	resp := request(http.MethodGet, "frame", "")
	if resp.Code != http.StatusOK || resp.Header().Get("X-Browser-Frame-Width") != "390" ||
		resp.Header().Get("X-Browser-Frame-Height") != "844" || resp.Body.Len() != 4 {
		t.Fatalf("frame returned status=%d, headers=%v, bytes=%d", resp.Code, resp.Header(), resp.Body.Len())
	}
	if action := request(http.MethodPost, "extension-action", `{"extension_id":"fixture","action":"open_popup"}`); action.Code != http.StatusOK || action.Body.String() != `{"result":{"opened":true}}` {
		t.Fatalf("extension action: %d %s", action.Code, action.Body)
	}
	if history := request(http.MethodGet, "navigation-history", ""); history.Code != http.StatusOK || !strings.Contains(history.Body.String(), `"currentIndex":0`) {
		t.Fatalf("history unavailable: %d %s", history.Code, history.Body)
	}
	staleHistory.Store(true)
	if res := request(http.MethodGet, "navigation-history", ""); res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "history_extension_outdated") || strings.Contains(res.Body.String(), "private-provider-detail") {
		t.Fatalf("unexpected extension update response: %d %s", res.Code, res.Body)
	}
	if navigation := request(http.MethodPost, "navigate", `{"operation":"go-back"}`); navigation.Code != http.StatusConflict || !strings.Contains(navigation.Body.String(), "navigation_unavailable") || strings.Contains(navigation.Body.String(), "private-provider-detail") {
		t.Fatalf("unexpected history boundary response: %d %s", navigation.Code, navigation.Body)
	}
	private.Store(true)
	resp = request(http.MethodGet, "frame", "")
	if resp.Code != http.StatusLocked || resp.Body.Len() != 0 || resp.Header().Get("ETag") != "" {
		t.Fatalf("private frame must carry only the locked status, got %d, headers=%v, bytes=%d", resp.Code, resp.Header(), resp.Body.Len())
	}
}
