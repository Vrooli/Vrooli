package driver

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestChannelKeyBoundToExactDriver(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed redirected driver credential")
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Values(commandHeader); len(v) != 1 || v[0] != "secret" {
			t.Error("missing driver command key")
		}
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	client, err := NewClientWithURL(source.URL, WithTransportKey("secret"))
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{source.URL, destination.URL} {
		req, _ := http.NewRequest("GET", addr, nil)
		res, err := client.httpClient.Do(req)
		if addr == source.URL {
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 307 || req.Header.Get(commandHeader) != "" {
				t.Fatal("redirect followed or caller request mutated")
			}
		} else if err == nil {
			res.Body.Close()
			t.Fatal("off-origin driver command dispatched")
		}
	}
	for _, addr := range []string{"http://driver.example.invalid", "https://userinfo@driver.example.invalid"} {
		if _, err := NewClientWithURL(addr, WithTransportKey("secret")); err == nil {
			t.Error("untrusted authenticated origin accepted")
		}
	}
}

func TestChannelCallbackIndependentFromDriverKey(t *testing.T) {
	t.Setenv("PLAYWRIGHT_DRIVER_PORT", "43843")
	t.Setenv(PlaywrightDriverEnv, "http://127.0.0.1:43843")
	guard := CallbackOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(callbackHeader) != "" {
			t.Error("private channel secret retained")
		}
		w.WriteHeader(204)
	}))
	for _, keys := range [][]string{nil, {commandKey()}, {callbackKey(), callbackKey()}, {callbackKey()}} {
		req := httptest.NewRequest("POST", "/internal", nil)
		for _, key := range keys {
			req.Header.Add(callbackHeader, key)
		}
		res := httptest.NewRecorder()
		guard.ServeHTTP(res, req)
		want := 401
		if len(keys) == 1 && keys[0] == callbackKey() {
			want = 204
		}
		if res.Code != want {
			t.Fatalf("callback admission = %d, want %d", res.Code, want)
		}
	}
}

func TestChannelProtectedRefusalsDoNotDiscloseInput(t *testing.T) {
	for _, tc := range []struct {
		op         string
		status     int
		body, want string
	}{
		{"close", 404, `{"error":{"code":"SESSION_NOT_FOUND","message":"private"}}`, `{"error":{"code":"SESSION_NOT_FOUND"}}`},
		{"submit", 409, `{"operation_class":"protected_submit","status":"refused","value":"private"}`, `{"operation_class":"protected_submit","status":"refused"}`},
		{"close", 400, `{"error":{"code":"SESSION_NOT_FOUND"}}`, ""},
		{"submit", 409, `{"operation_class":"protected_submit","status":"submitted"}`, ""},
		{"fill", 409, `{"operation_class":"protected_submit","status":"refused"}`, ""},
		{"submit", 409, "private", ""},
	} {
		if got := string(protectedRefusal("/protected/session/id/"+url.PathEscape(tc.op), tc.status, []byte(tc.body))); got != tc.want {
			t.Errorf("wrong refusal for %s, %d", tc.op, tc.status)
		}
	}
}

func TestManagedEndpointTracksAllocatedPort(t *testing.T) {
	t.Setenv(PlaywrightDriverEnv, "")
	t.Setenv("PLAYWRIGHT_DRIVER_PORT", "")
	for _, port := range []string{"", "24523", "0", "70000", "invalid", "1234/extra"} {
		t.Setenv("PLAYWRIGHT_DRIVER_PORT", port)
		got, err := Endpoint()
		switch port {
		case "", "24523":
			want := DefaultDriverURL
			if port != "" {
				want = "http://127.0.0.1:" + port
			}
			if got != want || !LocalEndpoint(got) || err != nil {
				t.Errorf("port %q: %q %v", port, got, err)
			}
		default:
			if err == nil {
				t.Errorf("accepted invalid allocated port %q", port)
			}
		}
	}
}
