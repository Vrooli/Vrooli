package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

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
