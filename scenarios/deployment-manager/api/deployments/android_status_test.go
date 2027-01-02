package deployments

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMatrixLookupRejectsInvalidIDsAndRefusesRedirects(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/validation/matrices/run-1" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := HTTPAndroidRamp{port: androidTestPort(server), Authorization: androidTestToken}
	for _, id := range []string{"", "..", "a/b", "a?b", "a#b", "\\", "%2f"} {
		if _, err := client.Status(t.Context(), id); err == nil {
			t.Error(id)
		}
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	if _, err := client.Status(t.Context(), "run-1"); err == nil || calls != 1 {
		t.Errorf("redirect: %v calls %d", err, calls)
	}
}

func androidTestToken(context.Context) (string, error) { return "Bearer scoped-android-token", nil }

func androidTestPort(server *httptest.Server) func(context.Context) (int, error) {
	return func(context.Context) (int, error) { return server.Listener.Addr().(*net.TCPAddr).Port, nil }
}

func TestMatrixInvalidDiscoveryPortFailsBeforeCredentials(t *testing.T) {
	for _, port := range []int{-1, 0, 65536} {
		client := HTTPAndroidRamp{port: func(context.Context) (int, error) { return port, nil }, Authorization: func(context.Context) (string, error) { t.Fatal("unexpected credential lookup"); return "", nil }}
		if _, err := client.Status(t.Context(), "run-1"); err == nil {
			t.Fatal(port)
		}
	}
}

func TestMatrixCredentialsCannotChangeTheProducer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/validation/matrices/run-1" {
			t.Errorf("unexpected path: %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer scoped-android-token" {
			t.Error("missing scoped credential")
		}
		_, _ = w.Write([]byte(`{"run_id":"run-1"}`))
	}))
	defer server.Close()
	client := HTTPAndroidRamp{port: androidTestPort(server)}
	client.Authorization = func(context.Context) (string, error) {
		client.port = nil
		return "Bearer scoped-android-token", nil
	}
	session, err := client.service(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	run, err := session.matrix(t.Context(), "run-1", false)
	if err != nil || run["run_id"] != "run-1" {
		t.Fatalf("unexpected result: %v %v", run, err)
	}
}

func TestAndroidTransportRejectsOtherAuthorities(t *testing.T) {
	unexpected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request reached a different service")
	}))
	defer unexpected.Close()
	producer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected authority was forwarded to producer")
	}))
	defer producer.Close()
	port, err := androidTestPort(producer)(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	client := androidClient(port)
	defer client.CloseIdleConnections()
	for _, origin := range []string{unexpected.URL, "http://" + androidHost + ":8080", "https://" + androidHost} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, origin, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer scoped-android-token")
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			t.Errorf("accepted foreign destination %s", origin)
		}
	}
}
