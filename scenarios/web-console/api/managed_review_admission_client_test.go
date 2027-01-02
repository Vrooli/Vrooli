package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestManagedReviewHTTPAdmissionUsesPeerBearerAndExactReadReceipt(t *testing.T) {
	fingerprint := strings.Repeat("a", 64)
	key := managedReviewAdmissionKey{SessionID: "session", Fingerprint: fingerprint}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			SessionID   string `json:"web_console_session_id"`
			Fingerprint string `json:"create_fingerprint"`
		}
		if r.Method != http.MethodPost || r.URL.Path != managedReviewAdmissionPath || r.Header.Get("Authorization") != "Bearer admission-peer" ||
			json.NewDecoder(r.Body).Decode(&request) != nil || request.SessionID != key.SessionID || request.Fingerprint != key.Fingerprint {
			t.Errorf("unexpected admission read: %s %s request=%+v", r.Method, r.URL.Path, request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"web_console_session_id":"session","create_fingerprint":"` + fingerprint + `","prior_owner_generation":"","thread_id":"","kind":"research-desk-commission-manager"}`))
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := managedReviewHTTPClient{baseURL: base, transport: server.Client(),
		token:      func(context.Context) (string, error) { return "callback-peer", nil },
		admitToken: func(context.Context) (string, error) { return "admission-peer", nil }}
	got, err := client.ReviewAdmission(t.Context(), key)
	if err != nil || got == nil || got.Key != key || got.Kind != researchReviewManagerAdmission || got.RecoveryIdentity != "" {
		t.Fatalf("admission=%+v err=%v", got, err)
	}
}

func TestManagedReviewHTTPAdmissionFailsClosedOnNonExactReceipt(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusConflict} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
			defer server.Close()
			base, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := managedReviewHTTPClient{baseURL: base, transport: server.Client(), token: func(context.Context) (string, error) { return "dedicated-peer", nil }}
			if got, err := client.ReviewAdmission(t.Context(), managedReviewAdmissionKey{SessionID: "session", Fingerprint: strings.Repeat("a", 64)}); err == nil || got != nil {
				t.Fatalf("non-exact receipt accepted: %+v %v", got, err)
			}
		})
	}
}
