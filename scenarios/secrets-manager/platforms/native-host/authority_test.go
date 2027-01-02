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

	"github.com/vrooli/secrets-manager-native-host/protocol"
)

func TestHTTPAuthorityDrivesBoundHostSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer owner-token" || r.Header.Get("X-Secrets-Manager-Native-Host-Token") != "transport-token" {
			http.Error(w, "missing authority headers", http.StatusUnauthorized)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/api/v1/native-host/enroll":
			if body["extension_id"] != "extension-fixture" {
				http.Error(w, "wrong extension", http.StatusBadRequest)
				return
			}
		case "/api/v1/native-host/unlock":
			if body["grant_id"] != "grant-fixture" || body["field"] != "password" {
				http.Error(w, "wrong grant", http.StatusBadRequest)
				return
			}
		case "/api/v1/native-host/fill":
			_ = json.NewEncoder(w).Encode(map[string]string{"credential": "authority-secret"})
			return
		case "/api/v1/native-host/metadata":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"grant_id": "grant-fixture", "item_id": "item-fixture", "name": "Fixture", "type": "login", "revision": 1}}})
			return
		case "/api/v1/native-host/save", "/api/v1/native-host/update":
			_ = json.NewEncoder(w).Encode(map[string]any{"item_id": "item-fixture", "name": "Fixture", "type": "login", "revision": 1})
			return
		case "/api/v1/native-host/revoke":
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}))
	defer server.Close()
	authority := &httpAuthority{baseURL: server.URL, transportToken: "transport-token", client: server.Client(), sessions: make(map[string]httpAuthoritySession)}
	host := protocol.NewHost(authority)

	enroll := nativeProtocolRequest("enroll", "enroll-http")
	enroll.Payload["workspace_id"] = "workspace-fixture"
	enroll.Payload["enrollment_token"] = "owner-token"
	if response := host.Handle(context.Background(), enroll); !response.OK {
		t.Fatalf("enroll = %+v", response)
	}
	unlock := nativeProtocolRequest("unlock", "unlock-http")
	unlock.Payload["workspace_id"] = "workspace-fixture"
	unlock.Payload["grant_id"] = "grant-fixture"
	unlock.Payload["field"] = "password"
	unlock.Payload["session_token"] = "owner-token"
	unlockResponse := host.Handle(context.Background(), unlock)
	if !unlockResponse.OK {
		t.Fatalf("unlock = %+v", unlockResponse)
	}
	fill := nativeProtocolRequest("fill", "fill-http")
	fill.SessionID = unlockResponse.SessionID
	fill.Payload["field"] = "password"
	fillResponse := host.Handle(context.Background(), fill)
	if !fillResponse.OK || fillResponse.Payload["credential"] != "authority-secret" {
		t.Fatalf("fill = %+v", fillResponse)
	}
	revoke := nativeProtocolRequest("revoke", "revoke-http")
	revoke.SessionID = unlockResponse.SessionID
	if response := host.Handle(context.Background(), revoke); !response.OK {
		t.Fatalf("revoke = %+v", response)
	}
}

func TestNativeHostAuthorityConfigurationFailsClosed(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv(nativeHostBaseURL, "")
	t.Setenv(nativeHostTransport, "")
	if authority := newHTTPAuthorityFromEnv(); authority != nil {
		t.Fatal("authority was configured without endpoint and transport token")
	}

	t.Setenv(nativeHostBaseURL, "http://127.0.0.1:1")
	t.Setenv(nativeHostTransport, "transport-token")
	if authority := newHTTPAuthorityFromEnv(); authority == nil {
		t.Fatal("authority was not created from complete configuration")
	}
}

func nativeProtocolRequest(operation, nonce string) protocol.Request {
	return protocol.Request{
		Protocol: protocol.ProtocolName, RequestID: "request-" + nonce, Operation: operation,
		ExtensionID: "extension-fixture", Nonce: nonce, ExpiresAt: time.Now().UTC().Add(time.Minute).Unix(),
		Scope:   protocol.Scope{Origin: "https://example.test", TabID: "tab-1", FrameID: "frame-1", DocumentID: "document-1", ItemID: "item-fixture", Revision: 1},
		Payload: map[string]string{},
	}
}

func TestPrivateDeviceConfiguration(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	for _, url := range []string{"http://example.test:80", "http://127.0.0.1:1234/redirect", "http://user@127.0.0.1:90"} {
		if err := (hostConfig{URL: url, Device: "fixture"}).save(); err == nil {
			t.Fatal("accepted invalid endpoint")
		}
	}
	expected := hostConfig{URL: "http://127.0.0.1:1234", Device: "fixture"}
	if err := expected.save(); err != nil {
		t.Fatal(err)
	}
	if loadConfig() != expected {
		t.Fatal("pairing did not persist")
	}
	if err := os.Chmod(configPath(), 0644); err != nil {
		t.Fatal(err)
	}
	if loadConfig() != (hostConfig{}) {
		t.Fatal("accepted world-readable pairing")
	}
}

func TestProjectTransportRequiresOptInAndMatchingEndpoint(t *testing.T) {
	for _, key := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(key, t.TempDir())
	}
	t.Setenv(nativeHostBaseURL, "")
	t.Setenv(nativeHostTransport, "")
	c := hostConfig{URL: "http://127.0.0.1:1234", Device: "fixture", ProjectTransport: true}
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	never := func() (string, error) { t.Fatal("unexpected project token lookup"); return "", nil }
	if configuredAuthority(never).(*httpAuthority).transportToken != "fixture" {
		t.Fatal("lost pairing")
	}
	c.Device = ""
	write := func() {
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configPath(), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if configuredAuthority(func() (string, error) { return "", os.ErrNotExist }) != nil {
		t.Fatal("missing project token must fail closed")
	}
	if configuredAuthority(func() (string, error) { return "project", nil }).(*httpAuthority).transportToken != "project" {
		t.Fatal("missing transport")
	}
	t.Setenv(nativeHostBaseURL, "http://127.0.0.1:9876")
	configuredAuthority(never)
	t.Setenv(nativeHostBaseURL, "")
	c.ProjectTransport = false
	write()
	configuredAuthority(never)
}

func TestPublicWindowAndProtectedUseOmitOwnerCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/native-host/window" {
			http.Error(w, `{"error":"vault_session_required"}`, 401)
			return
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Secrets-Manager-Native-Host-Token") != "" {
			t.Error("public operation forwarded credentials")
		}
		switch r.URL.Path {
		case "/api/v1/shared/items":
			if r.Method != "GET" {
				t.Error("wrong discovery method")
			}
			w.Write([]byte(`{"items":[{"id":"1","name":"Shared","who":"every_agent","type":"login","password":"hidden"},{"id":"2","who":"some_agents","name":"hidden"}]}`))
		case "/api/v1/shared/browser":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["origin"] != "https://example.test" || body["item_id"] != "1" || len(body) != 3 {
				t.Errorf("invalid scope: %v", body)
			}
			w.Write([]byte(`{"status":"filled","session":"fixture"}`))
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	host := protocol.NewHost(&httpAuthority{baseURL: server.URL, transportToken: "transport-fixture", client: server.Client()})
	window := host.Handle(t.Context(), nativeProtocolRequest("window", "fixture-window"))
	if !window.OK || !strings.Contains(window.Payload["window"], "Shared") || strings.Contains(window.Payload["window"], "hidden") {
		t.Fatalf("unexpected window %+v", window)
	}
	req := nativeProtocolRequest("shared-browser", "fixture-use")
	req.Payload = map[string]string{"action": "fill", "item_id": "1", "origin": "https://wrong.test", "session_token": "owner-fixture"}
	if resp := host.Handle(t.Context(), req); !resp.OK || resp.Payload["session"] != "fixture" {
		t.Fatalf("unexpected response %+v", resp)
	}
}
