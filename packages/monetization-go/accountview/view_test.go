package accountview

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLinkedAccountsCannotBeForgedOrRedirected(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("invalid account read")
		}
		switch r.URL.Path {
		case "/api/v1/business-accounts":
			fmt.Fprint(w, `{"accounts":[{"id":"mine","token":"private"}]}`)
		case "/api/v1/usage/business-account-summary":
			if r.URL.Query().Get("business_account_id") != "mine" {
				t.Error("sent unlinked ID")
			}
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		default:
			t.Error("unexpected customer route")
		}
	}))
	defer srv.Close()
	view, err := Read(t.Context(), srv.URL, "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	copy := view.Accounts()
	if len(copy) != 1 || copy[0].ID != "mine" {
		t.Fatal(copy)
	}
	data, err := json.Marshal([]any{copy, view})
	if err != nil || strings.Contains(string(data), "token") || strings.Contains(string(data), "private") {
		t.Fatal("credentials exposed")
	}
	copy[0].ID = "other"
	if _, err := view.ComputeAllowance(t.Context(), "other"); err != ErrUnlinked {
		t.Fatal(err)
	}
	if _, err := view.Usage(t.Context(), "other"); err != ErrUnlinked {
		t.Fatal(err)
	}
	if _, err := view.Usage(t.Context(), "mine"); err == nil {
		t.Fatal("accepted redirect")
	}
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestUsagePreservesMissingValuesTierLimitAndFundingMode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/business-accounts":
			fmt.Fprint(w, `{"accounts":[{"id":"mine"}]}`)
		case "/api/v1/usage/business-account-summary":
			fmt.Fprint(w, `{"business_account_id":"mine","limits":{"ai_credits":5},"remaining":{"ai_credits":-1},"usage":{"ai_credits":null},"wallet":{"available":127,"on_hold":2,"livemode":false}}`)
		default:
			t.Error("unexpected operation")
		}
	}))
	defer srv.Close()
	view, err := Read(t.Context(), srv.URL, "session")
	if err != nil {
		t.Fatal(err)
	}
	summary, err := view.Usage(t.Context(), "mine")
	if err != nil {
		t.Fatal(err)
	}
	if amount, ok := summary.Used["ai_credits"]; !ok || amount != nil {
		t.Fatal("substituted zero for missing usage")
	}
	if summary.Wallet == nil || summary.Wallet.Live || *summary.Limits["ai_credits"] != 5 || *summary.Remaining["ai_credits"] != -1 {
		t.Fatal("lost funding or tier information")
	}
}
