package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAuthenticatedProviderCallDoesNotFollowRedirects(t *testing.T) {
	var forwarded atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/destination", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/destination", func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) })
	mux.HandleFunc("/error", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private provider message", 503) })
	server := httptest.NewServer(mux)
	defer server.Close()
	client := server.Client()
	token := func(context.Context) (string, error) { return "fixture", nil }
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		if err := DoJSONRequest(context.Background(), token, client, server.URL, "", "fixture", method, "/redirect", nil, nil); err == nil || forwarded.Load() != 0 {
			t.Fatalf("%s redirected", method)
		}
	}
	if client.CheckRedirect != nil {
		t.Fatal("call changed the shared client")
	}
	if err := DoJSONRequest(context.Background(), token, client, server.URL, "", "fixture", http.MethodGet, "/error", nil, nil); !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), "private provider message") {
		t.Fatalf("provider body or details escaped: %v", err)
	}
}
