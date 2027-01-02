package cliutil

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserReceiptOwner(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		ok     bool
	}{
		{"granted", 200, `{"grant_receipt":"grant:opaque","capability":{}}`, true},
		{"disabled", 403, "sensitive", false},
		{"expired", 401, "sensitive", false},
		{"missing", 200, `{}`, false},
		{"invalid", 200, `{"grant_receipt":"sensitive\n"}`, false},
		{"redirect", 307, "sensitive", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.RequestURI() != "/api/v1/browser/resolve-context" || r.Header.Get(HeaderAgentIdentityToken) != "signed" || r.ContentLength != 0 {
					t.Error("unexpected context request")
				}
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			receipt, err := readBrowserGrant(context.Background(), srv.URL, "signed")
			if tc.ok {
				if err != nil || receipt != "grant:opaque" {
					t.Fatal("missing receipt")
				}
			} else if err == nil || receipt != "" || strings.Contains(err.Error(), "sensitive") {
				t.Fatal("invalid context response accepted or disclosed")
			}
		})
	}
}
