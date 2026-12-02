package main

import (
	"net/http"
	"testing"
	"time"
)

func TestOwnerEndpointKeepsTheDiscoveredOrigin(t *testing.T) {
	got, err := ownerEndpoint("https://owner.example.test/prefix/", "/api/v1/items?id=example")
	if err != nil || got != "https://owner.example.test/prefix/api/v1/items?id=example" {
		t.Fatalf("owner route = %q, %v", got, err)
	}
	for _, route := range []string{"relative", "//other.example.test", "/api/../items", "/api/%2e%2e/items"} {
		if _, err := ownerEndpoint("https://owner.example.test", route); err == nil {
			t.Errorf("expected route rejection for %q", route)
		}
	}
}

func TestOwnerRedirectRequiresSameOrigin(t *testing.T) {
	makeRequest := func(raw string) *http.Request {
		t.Helper()
		r, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	client := ownerHTTPClient(time.Second)
	via := []*http.Request{makeRequest("https://owner.example.test/start")}
	if err := client.CheckRedirect(makeRequest("https://owner.example.test/result"), via); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"https://other.example.test/result", "http://owner.example.test/result", "https://owner.example.test:8888/result"} {
		if err := client.CheckRedirect(makeRequest(target), via); err != http.ErrUseLastResponse {
			t.Errorf("cross-origin redirect permitted for %q: %v", target, err)
		}
	}
}
