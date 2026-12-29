package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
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

func TestDeviceTargetsProxyAuthorizesAndBoundsOwnerRequests(t *testing.T) {
	const target = "android-a01b02c03d04e05f"
	const action = `{"kind":"tap","x":12,"y":33,"width":1080,"height":2400}`
	const start = deviceTargetsPath + "/emulators/Aquila_api36/start"
	const boot = deviceTargetsPath + "/emulators/Aquila_api36/boot"
	const physical = deviceTargetsPath + "/physical"
	const reconnect = deviceTargetsPath + "/" + target + "/reconnect"
	const ready = deviceTargetsPath + "/" + target + "/ready"
	history := deviceTargetsPath + "/" + target + "/history"
	image := history + "/" + uuid.NewString()
	lease := uuid.NewString()
	calls := make(chan string, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		if r.Header.Get("Authorization") != "" ||
			r.Header.Get(deviceTargetOwnerHeader) != fmt.Sprintf("%x", sha256.Sum256([]byte("verified-owner"))) ||
			r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Error("request did not isolate and bind the gateway identity")
		}
		w.Header().Set("Set-Cookie", "upstream=private")
		wantPrepareWriter := ""
		if r.URL.Path == ready || r.URL.Path == reconnect {
			wantPrepareWriter = "1"
		}
		if r.Header.Get(deviceTargetPrepareHeader) != wantPrepareWriter {
			t.Errorf("wrong verified Prepare authority for %s", r.URL.Path)
		}
		switch r.URL.Path {
		case deviceTargetsPath + "/emulators", start, boot, physical, reconnect:
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get(deviceTargetLeaseHeader) != "" || len(body) != 0 {
				t.Error("target setup must forward only the selected resource path")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{}`)
		case ready:
			body, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || r.Header.Get(deviceTargetLeaseHeader) != "" || len(body) != 0 || r.URL.RawQuery != "" {
				t.Error("Prepare forwarded unexpected authority or input")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":%q,"driver":"idle","screen_state":"on","lock_state":"unlocked","can_observe":true,"can_control":true}`, target)
		case deviceTargetsPath + "/" + target + "/input":
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get(deviceTargetLeaseHeader) != lease || string(body) != action {
				t.Error("wrong bound input")
			}
			w.WriteHeader(http.StatusNoContent)
		case deviceTargetsPath + "/" + target + "/frame", image:
			if r.Header.Get(deviceTargetLeaseHeader) != "" {
				t.Error("passive observation forwarded a control token")
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG"))
		case history:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"checkpoints":[]}`)
		case deviceTargetsPath:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"targets":[]}`)
		default:
			http.Redirect(w, r, "https://outside.invalid", http.StatusFound)
		}
	}))
	defer upstream.Close()
	client := upstream.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	p := &deviceTargetsProxy{
		resolve: func(context.Context) (string, error) { return upstream.URL, nil },
		client:  client,
	}
	router := mux.NewRouter()
	p.mount(router)
	for _, test := range []struct {
		method, path, origin, scope, body string
		kind                              identity.ActorKind
		status                            int
		forwarded                         bool
	}{
		{http.MethodGet, deviceTargetsPath, "", "", "", "", http.StatusForbidden, false},
		{http.MethodGet, deviceTargetsPath, "", "web-console:read", "", identity.ActorAgent, http.StatusForbidden, false},
		{http.MethodGet, deviceTargetsPath, "", "web-console:read", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, deviceTargetsPath + "/emulators", "", "web-console:read", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, physical, "", "web-console:read", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, physical, "", "web-console:read", "", identity.ActorAgent, http.StatusForbidden, false},
		{http.MethodPost, reconnect, "http://console.test", "web-console:read", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, reconnect, "https://different.test", "web-console:write", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, reconnect, "http://console.test", "web-console:write", "ignored", identity.ActorHuman, http.StatusOK, true},
		{http.MethodPost, ready, "http://console.test", "web-console:write", "", identity.ActorAgent, http.StatusForbidden, false},
		{http.MethodPost, ready, "http://console.test", "web-console:write", "", identity.ActorService, http.StatusForbidden, false},
		{http.MethodPost, ready, "http://console.test", "web-console:read", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, ready, "", "web-console:write", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, ready, "https://different.test", "web-console:write", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, ready, "http://console.test", "web-console:write", `{"auth_profile_id":"injected"}`, identity.ActorHuman, http.StatusBadRequest, false},
		{http.MethodPost, ready + "?owner=forged", "http://console.test", "web-console:write", "", identity.ActorHuman, http.StatusBadRequest, false},
		{http.MethodPost, ready, "http://console.test", "web-console:write", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodPost, start, "http://console.test", "web-console:read", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, start, "", "web-console:write", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, deviceTargetsPath + "/emulators/-Aquila/start", "http://console.test", "web-console:write", "", identity.ActorHuman, http.StatusBadRequest, false},
		{http.MethodPost, start, "http://console.test", "web-console:write", "ignored", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, boot, "", "web-console:read", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodPost, boot, "http://console.test", "web-console:read", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, boot, "http://console.test", "web-console:write", "ignored", identity.ActorHuman, http.StatusBadRequest, false},
		{http.MethodPost, boot, "http://console.test", "web-console:write", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, deviceTargetsPath + "/" + target + "/frame", "", "web-console:read", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, history, "", "web-console:read", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, image, "", "web-console:read", "", identity.ActorHuman, http.StatusOK, true},
		{http.MethodGet, image, "", "web-console:read", "", identity.ActorAgent, http.StatusForbidden, false},
		{http.MethodGet, image, "https://unrelated.test", "web-console:read", "", identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodGet, history + "/not-a-checkpoint", "", "web-console:read", "", identity.ActorHuman, http.StatusBadRequest, false},
		{http.MethodGet, deviceTargetsPath + "/" + target + "/state", "", "web-console:read", "", identity.ActorHuman, http.StatusBadGateway, true},
		{http.MethodGet, deviceTargetsPath + "/android%3Binvalid/frame", "", "web-console:read", "", identity.ActorHuman, http.StatusBadRequest, false},
		{http.MethodPost, deviceTargetsPath + "/" + target + "/input", "http://different.test", "web-console:write", action, identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, deviceTargetsPath + "/" + target + "/input", "http://console.test", "web-console:read", action, identity.ActorHuman, http.StatusForbidden, false},
		{http.MethodPost, deviceTargetsPath + "/" + target + "/input", "http://console.test", "web-console:write", strings.Repeat("x", (16<<10)+1), identity.ActorHuman, http.StatusRequestEntityTooLarge, false},
		{http.MethodPost, deviceTargetsPath + "/" + target + "/input", "http://console.test", "web-console:write", action, identity.ActorHuman, http.StatusNoContent, true},
	} {
		req := httptest.NewRequest(test.method, "http://console.test"+test.path, strings.NewReader(test.body))
		req.Header.Set("X-Device-Target-Owner", "caller-forged")
		req.Header.Set(deviceTargetPrepareHeader, "1")
		req.Header.Set("Cookie", "human=private")
		req.Header.Set("Origin", test.origin)
		req.Header.Set(deviceTargetLeaseHeader, lease)
		if test.kind != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
				Kind: test.kind, Source: identity.SourcePersonalLocal, Subject: "verified-owner", Verified: true, Scopes: []string{test.scope},
			}))
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != test.status {
			t.Fatalf("%s %s returned %d, want %d", test.method, test.path, res.Code, test.status)
		}
		if test.path == ready && res.Code == http.StatusOK {
			var state struct {
				ID         string `json:"id"`
				Screen     string `json:"screen_state"`
				Lock       string `json:"lock_state"`
				CanPrepare bool   `json:"can_prepare"`
			}
			if err := json.NewDecoder(res.Body).Decode(&state); err != nil || state.ID != target || state.Screen != "on" || state.Lock != "unlocked" || state.CanPrepare {
				t.Fatalf("Prepare did not return the refreshed target directly: %+v, %v", state, err)
			}
		}
		if res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("Set-Cookie") != "" || res.Header().Get("Location") != "" {
			t.Fatal("provider response headers were exposed")
		}
		select {
		case path := <-calls:
			if !test.forwarded || path != test.path {
				t.Fatalf("unexpected upstream call %s", path)
			}
		default:
			if test.forwarded {
				t.Fatalf("expected provider call %s", test.path)
			}
		}
	}
}

func TestWorkspaceStreamsBindReadAuthorityUntilItExpires(t *testing.T) {
	const browserPath = browserTargetsPath + "/c183c1e9-610a-4aa2-bc37-819c57db85ac/"
	const devicePath = deviceTargetsPath + "/android-a01b02c03d04e05f/"
	for _, tc := range []struct{ path, owner, lease, content, sample string }{
		{devicePath + "frame-stream", deviceTargetOwnerHeader, deviceTargetLeaseHeader, "application/octet-stream", string(make([]byte, 12))},
		{devicePath + "activity", deviceTargetOwnerHeader, deviceTargetLeaseHeader, "application/x-ndjson", "\n{\"kind\":\"typing\"}\n"},
		{browserPath + "activity", "X-Browser-Target-Owner", browserTargetLeaseHeader, "application/x-ndjson", "\n{\"kind\":\"typing\"}\n"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			checkWorkspaceStream(t, tc.path, tc.owner, tc.lease, tc.content, tc.sample)
		})
	}
}

func checkWorkspaceStream(t *testing.T, path, ownerHeader, leaseHeader, contentType, sample string) {
	var calls atomic.Int32
	upstreamDone := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		owner := fmt.Sprintf("%x", sha256.Sum256([]byte("verified-owner")))
		if r.Method != http.MethodGet || r.URL.Path != path || r.URL.RawQuery != "" ||
			r.Header.Get(ownerHeader) != owner || r.Header.Get(leaseHeader) != "" ||
			r.Header.Get(deviceTargetPrepareHeader) != "" || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Authorization") != "" {
			t.Error("stream did not keep caller credentials apart from provider authority")
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Set-Cookie", "provider=private")
		_, _ = io.WriteString(w, sample)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(upstreamDone)
	}))
	defer provider.Close()
	proxy := &deviceTargetsProxy{
		resolve: func(context.Context) (string, error) { return provider.URL, nil },
		client:  provider.Client(),
	}
	router := mux.NewRouter()
	proxy.mount(router)
	(&browserTargetsProxy{resolve: proxy.resolve, client: proxy.client}).mount(router)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "fixture" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: "verified-owner", Source: identity.SourcePersonalLocal,
				Verified: true, Scopes: []string{"web-console:read"}, ExpiresAt: time.Now().Add(500 * time.Millisecond),
			}))
		}
		router.ServeHTTP(w, r)
	}))
	defer gateway.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for _, check := range []struct {
		authorization, fetchSite string
		status                   int
	}{
		{"", "same-origin", http.StatusForbidden},
		{"fixture", "cross-site", http.StatusForbidden},
		{"fixture", "same-origin", http.StatusOK},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, gateway.URL+path+"?ignored=1", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", check.authorization)
		req.Header.Set("Sec-Fetch-Site", check.fetchSite)
		req.Header.Set("Cookie", "browser=private")
		req.Header.Set(ownerHeader, "caller-forged")
		req.Header.Set(leaseHeader, uuid.NewString())
		req.Header.Set(deviceTargetPrepareHeader, "1")
		res, err := gateway.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != check.status || res.Header.Get("Set-Cookie") != "" {
			t.Fatalf("unexpected stream response: status %d, headers %v", res.StatusCode, res.Header)
		}
		if check.status != http.StatusOK {
			if calls.Load() != 0 {
				t.Fatal("unverified viewer reached provider")
			}
			continue
		}
		if res.Header.Get("Content-Type") != contentType || res.Header.Get("X-Accel-Buffering") != "no" {
			t.Fatalf("unexpected relay headers: %v", res.Header)
		}
		heartbeat := make([]byte, len(sample))
		if _, err := io.ReadFull(res.Body, heartbeat[:]); err != nil || string(heartbeat) != sample {
			t.Fatalf("stream did not flush a complete heartbeat: %v", err)
		}
	}
	select {
	case <-upstreamDone:
	case <-ctx.Done():
		t.Fatal("provider stream stayed open past the viewer's verified expiry")
	}
}

func TestDeviceTargetHandoffRelaysOnlyTrustedDecision(t *testing.T) {
	const target = "emulator-avd-00000000000000000000000000000001"
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte("owner")))
	runID, lease := uuid.New(), uuid.NewString()
	path := deviceTargetsPath + "/" + target + "/return"
	calls := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- struct{}{}
		var request deviceTargetOwnerHandoff
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if r.URL.Path != path || r.Header.Get(deviceTargetOwnerHeader) != owner || r.Header.Get(deviceTargetLeaseHeader) != lease ||
			request.ControlID != "human-epoch" || request.Decision.TargetID != target || request.Decision.RunID != runID ||
			request.Decision.GrantReceipt != "private-am-receipt" {
			t.Error("incorrect downstream handoff")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"driver":"agent"}`)
	}))
	defer upstream.Close()
	proxy := &deviceTargetsProxy{
		resolve: func(context.Context) (string, error) { return upstream.URL, nil },
		authorizeTurn: func(_ context.Context, gotTarget string, selection browserTargetHandoffSelection) (deviceTargetDecision, error) {
			if gotTarget != target || selection.SessionID != "owned-conversation" || selection.RunID != runID {
				return deviceTargetDecision{}, fmt.Errorf("handoff not authorized")
			}
			return deviceTargetDecision{TargetID: target, RunID: runID, OwnerKey: owner,
				GrantReceipt: "private-am-receipt", ExpiresAt: time.Now().Add(time.Minute)}, nil
		},
		client: upstream.Client(),
	}
	router := mux.NewRouter()
	proxy.mount(router)
	for _, tt := range []struct {
		body string
		want int
	}{
		{`{"web_console_session_id":"owned-conversation","control_id":"human-epoch","decision":{}}`, http.StatusBadRequest},
		{`{"web_console_session_id":"owned-conversation","control_id":"human-epoch"}`, http.StatusBadRequest},
		{fmt.Sprintf(`{"web_console_session_id":"foreign-conversation","control_id":"human-epoch","run_id":%q}`, runID.String()), http.StatusForbidden},
		{fmt.Sprintf(`{"web_console_session_id":"owned-conversation","control_id":"human-epoch","run_id":%q}`, runID.String()), http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://console.test"+path, strings.NewReader(tt.body))
		req.Header.Set("Origin", "https://console.test")
		req.Header.Set(deviceTargetLeaseHeader, lease)
		req.Header.Set(deviceTargetOwnerHeader, "forged")
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
			Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Subject: "owner", Verified: true, Scopes: []string{"web-console:write"},
		}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != tt.want || strings.Contains(response.Body.String(), "private-am-receipt") {
			t.Fatalf("got status %d, want %d", response.Code, tt.want)
		}
		if (len(calls) == 1) != (tt.want == http.StatusOK) {
			t.Fatal("unexpected Device Control dispatch")
		}
	}
}
