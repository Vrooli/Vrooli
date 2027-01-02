package researchdesk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetRetainedReviewPreservesUnknownEmptyAndDeadline(t *testing.T) {
	tests := []struct {
		name, review string
		known        bool
		deadline     bool
	}{
		{"unknown", `{"deadline":{"evidence":{"known":false,"reason":"ledger unreadable"}},"subjects":[]}`, false, false},
		{"known empty", `{"deadline":{"evidence":{"known":true}},"subjects":[]}`, true, false},
		{"known deadline", `{"deadline":{"value":"2026-12-08T12:00:00Z","evidence":{"known":true}},"subjects":["worker-a"]}`, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != getCommissionPath || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer service-token" {
					t.Errorf("unexpected request %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				_, _ = fmt.Fprintf(w, `{"commission":{"id":"commission-1","state":"COMMISSION_STATE_LIVE"},"retainedSupervisionReview":%s}`, tc.review)
			}))
			defer server.Close()
			reader := &ReviewReader{
				ResolveURL:    func(context.Context) (string, error) { return server.URL, nil },
				Authorization: func(context.Context) (string, error) { return "Bearer service-token", nil },
				HTTPClient:    server.Client(),
			}
			got, err := reader.GetRetainedReview(t.Context(), "commission-1")
			if err != nil {
				t.Fatal(err)
			}
			if got.Known != tc.known || (got.Deadline.IsZero() == tc.deadline) {
				t.Fatalf("schedule = %#v", got)
			}
		})
	}
}

func TestGetRetainedReviewRequiresExactLiveCommission(t *testing.T) {
	for _, result := range []string{
		`{"commission":{"id":"other","state":"COMMISSION_STATE_LIVE"},"retainedSupervisionReview":{"deadline":{"evidence":{"known":true}}}}`,
		`{"commission":{"id":"commission-1","state":"COMMISSION_STATE_PAUSED"},"retainedSupervisionReview":{"deadline":{"evidence":{"known":true}}}}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, result) }))
		reader := &ReviewReader{ResolveURL: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer service-token", nil }, HTTPClient: server.Client()}
		if _, err := reader.GetRetainedReview(t.Context(), "commission-1"); err == nil {
			t.Fatalf("accepted non-exact or non-live result: %s", result)
		}
		server.Close()
	}
}

func TestVerifyHandoffRequiresPositiveDeskResponse(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
		want   bool
	}{
		{`{"ready":true}`, 200, true}, {`{"ready":false}`, 200, false}, {`{"ready":true}`, 403, false}, {`{"ready":true}{}`, 200, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q map[string]string
			if r.URL.Path != "/api/v1/research/managed-dispatch/handoff" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture" ||
				json.NewDecoder(r.Body).Decode(&q) != nil || q["commission_id"] != "window" || q["packet_sha256"] != "digest" || q["contract_id"] != "research:topic:AU3" {
				t.Error("wrong peer request")
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		reader := &ReviewReader{ResolveURL: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }, HTTPClient: server.Client()}
		err := reader.VerifyHandoff(t.Context(), "window", "digest", "research:topic:AU3")
		server.Close()
		if (err == nil) != tc.want {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
