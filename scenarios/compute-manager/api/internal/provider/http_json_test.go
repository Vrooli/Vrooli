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

func fixtureKey(context.Context) (string, error) { return "fixture", nil }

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
	api := API{Name: "fixture", BaseURL: server.URL, HTTPClient: client, Token: fixtureKey}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		if err := api.Do(context.Background(), method, "/redirect", nil, nil, nil); err == nil || forwarded.Load() != 0 {
			t.Fatalf("%s redirected", method)
		}
	}
	if client.CheckRedirect != nil {
		t.Fatal("call changed the shared client")
	}
	if err := api.Get(context.Background(), "/error", nil); !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), "private provider message") {
		t.Fatalf("provider body or details escaped: %v", err)
	}
}

// Only a create can leave something behind when its answer is lost, and a
// refused key says nothing about whether a server exists.
func TestAnswersMapToWhatACallerCanActOn(t *testing.T) {
	for _, tc := range []struct {
		method        string
		status        int
		is, isNot     error
		reasonApplies bool
	}{
		{http.MethodGet, 401, ErrKeyRefused, ErrInstanceNotFound, false},
		{http.MethodPost, 401, ErrKeyRefused, ErrCreateResponseLost, false},
		{http.MethodPost, 502, ErrCreateResponseLost, ErrSoldOut, false},
		{http.MethodDelete, 502, ErrProviderUnavailable, ErrCreateResponseLost, false},
		{http.MethodPost, 429, ErrProviderUnavailable, ErrCreateResponseLost, false},
		{http.MethodPost, 412, ErrSoldOut, ErrCreateResponseLost, true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
		api := API{Name: "fixture", BaseURL: server.URL, Token: fixtureKey, Explain: func(int, []byte) Reason { return Reason{Code: "none_left", Err: ErrSoldOut} }}
		err := api.Do(context.Background(), tc.method, "/", nil, nil, nil)
		server.Close()
		var refused *Refusal
		if !errors.Is(err, tc.is) || errors.Is(err, tc.isNot) || !errors.As(err, &refused) || refused.Status != tc.status {
			t.Errorf("%s %d: %v", tc.method, tc.status, err)
		}
	}
}
