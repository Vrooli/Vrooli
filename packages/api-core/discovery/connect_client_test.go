package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScenarioConnectClientUsesResolvedOriginAsHost(t *testing.T) {
	observedHost := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observedHost <- r.Host
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, base := NewScenarioConnectClient("source-ledger-fixture")
	client.resolve = func(context.Context, string) (string, error) { return server.URL, nil }
	req, err := http.NewRequest(http.MethodGet, base+"/service", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if got, want := <-observedHost, server.Listener.Addr().String(); got != want {
		t.Fatalf("outbound Host = %q, want resolved origin %q", got, want)
	}
}

func TestScenarioConnectClientSendsAbsoluteOriginFormPath(t *testing.T) {
	requests := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.RequestURI
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, base := NewScenarioConnectClient("source-ledger-fixture")
	client.resolve = func(context.Context, string) (string, error) { return server.URL, nil }
	req, err := http.NewRequest(http.MethodGet, base+"/service/Some%2FMethod?encoding=json", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if got, want := <-requests, "/service/Some%2FMethod?encoding=json"; got != want {
		t.Fatalf("request target = %q, want %q", got, want)
	}
}

func TestScenarioConnectClientResolvesOnEachRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hits := make(chan string, 2)
	newEndpoint := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits <- name + r.URL.RequestURI()
			w.WriteHeader(http.StatusNoContent)
		}))
	}
	first := newEndpoint("first")
	defer first.Close()
	second := newEndpoint("second")
	defer second.Close()

	client, base := NewScenarioConnectClient("source-ledger-fixture")
	endpoint := ""
	client.resolve = func(callCtx context.Context, scenario string) (string, error) {
		if callCtx != ctx || scenario != "source-ledger-fixture" {
			t.Fatal("request lost its context or target")
		}
		if endpoint == "" {
			return "", errors.New("stopped")
		}
		return endpoint + "/fixture-prefix", nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/service/Procedure?encoding=json", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(req); err == nil {
		t.Fatal("client resolved a stopped target")
	}
	for _, attempt := range []struct{ endpoint, expected string }{
		{first.URL, "first/fixture-prefix/service/Procedure?encoding=json"},
		{second.URL, "second/fixture-prefix/service/Procedure?encoding=json"},
	} {
		endpoint = attempt.endpoint
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if got := <-hits; got != attempt.expected {
			t.Errorf("resolved %q, want %q", got, attempt.expected)
		}
	}
}
