package aigatewayclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeClient struct {
	baseURL string
	http    *http.Client
}

func TestResolveAndNewClientUseOneLocalFakeTransport(t *testing.T) {
	calls := 0
	serverCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverCalls++
		if r.URL.Path != "/synthetic" {
			t.Errorf("path = %q, want /synthetic", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	base, err := ResolveBaseURL(context.Background(), func(context.Context) (string, error) {
		calls++
		return " \t" + server.URL + "/// ", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	factoryCalls := 0
	client := NewClient(server.Client(), base, func(h *http.Client, url string) *fakeClient {
		factoryCalls++
		return &fakeClient{baseURL: url, http: h}
	})
	response, err := client.http.Get(client.baseURL + "/synthetic")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if calls != 1 || factoryCalls != 1 || serverCalls != 1 || client.baseURL != server.URL || client.http != server.Client() {
		t.Fatalf("resolver calls=%d factory calls=%d server calls=%d base=%q", calls, factoryCalls, serverCalls, client.baseURL)
	}
}

func TestResolveBaseURLPreservesResolverErrorAndRejectsMissingResolver(t *testing.T) {
	want := errors.New("synthetic discovery failure")
	calls := 0
	_, err := ResolveBaseURL(context.Background(), func(context.Context) (string, error) {
		calls++
		return "", want
	})
	if !errors.Is(err, want) || calls != 1 {
		t.Fatalf("error=%v calls=%d, want resolver error after one call", err, calls)
	}

	_, err = ResolveBaseURL(context.Background(), nil)
	if !errors.Is(err, ErrResolverUnavailable) {
		t.Fatalf("error=%v, want ErrResolverUnavailable", err)
	}
}

func TestResolveBaseURLEmptyAddressIsCallerPolicy(t *testing.T) {
	base, err := ResolveBaseURL(context.Background(), func(context.Context) (string, error) {
		return "  /  ", nil
	})
	if err != nil || base != "" {
		t.Fatalf("base=%q error=%v, want empty base and no error", base, err)
	}
}
