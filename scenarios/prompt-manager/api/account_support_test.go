package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
)

type fakeSupporter struct {
	support entitlementclient.Support
	offline bool
}

func (f *fakeSupporter) Current(context.Context) (entitlementclient.Support, error) {
	return f.support, nil
}

func (f *fakeSupporter) Refresh(context.Context) (entitlementclient.Support, error) {
	if f.offline {
		return entitlementclient.Support{}, errors.New("cable out")
	}
	return f.support, nil
}

func (f *fakeSupporter) SignedIn(context.Context) bool { return f.support.Supporter }

func TestAccountSupportReadsTheSharedRecord(t *testing.T) {
	serve := func(account supporterAccount, method, path string) (int, string) {
		router := mux.NewRouter()
		mountAccountSupport(router, account, func(*http.Request) string { return "http://computer.example/account" })
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	paid := &fakeSupporter{support: entitlementclient.Support{Supporter: true, Through: "support", CheckedAt: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}, offline: true}
	if code, body := serve(paid, http.MethodGet, "/account/support"); code != 200 || body != `{"supporter":true,"through":"support","checkedAt":"2027-01-02T03:04:05Z","signedIn":true}` {
		t.Fatalf("offline read = %d %s", code, body)
	}
	if code, _ := serve(paid, http.MethodPost, "/account/support/refresh"); code != http.StatusServiceUnavailable {
		t.Fatalf("offline refresh = %d", code)
	}
	if code, body := serve(nil, http.MethodPost, "/account/support/refresh"); code != 200 || body != `{"supporter":false,"through":"","signedIn":false}` {
		t.Fatalf("no account = %d %s", code, body)
	}
	signedOut := &fakeSupporter{}
	if code, body := serve(signedOut, http.MethodGet, "/account/support"); code != 200 || body != `{"supporter":false,"through":"","signedIn":false,"signInUrl":"http://computer.example/account"}` {
		t.Fatalf("signed out = %d %s", code, body)
	}
}
