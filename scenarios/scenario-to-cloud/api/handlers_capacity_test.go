package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCapacityReviewRejectsAmbiguousTargets(t *testing.T) {
	s := &Server{}
	const valid = "offer_id=website-verification&instance_id=42"
	for _, q := range []string{"", "offer_id=website-verification", "offer_id=other&instance_id=42", valid + "&instance_id=43", valid + "&offer_id=website-verification", valid + "&unrelated=1", valid + "%2Fdelete", valid + "%0A", valid + "%00", valid + "%20"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/preflight/capacity?"+q, nil)
		resp := httptest.NewRecorder()
		s.handleCapacityReview(resp, req)
		if resp.Code != http.StatusBadRequest || resp.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("selection %q got %d", q, resp.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/preflight/capacity?"+valid, nil)
	resp := httptest.NewRecorder()
	s.handleCapacityReview(resp, req)
	if resp.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing owner got %d", resp.Code)
	}
}
