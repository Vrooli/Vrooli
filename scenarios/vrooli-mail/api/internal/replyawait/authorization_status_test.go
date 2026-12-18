package replyawait

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestManagerAuthorizationStatusRequiresMatchingApprovedReceipt(t *testing.T) {
	const id = "b3298496-3512-47cb-8ebf-f3f08413a056"
	state, returned := "approved", id
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/authorizations/"+id+"/status" {
			t.Errorf("path: %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"authorization_id":%q,"state":%q}`, returned, state)
	}))
	defer server.Close()
	s := managerAuthorizationStatus{resolve: func(context.Context) (string, error) { return server.URL, nil }, client: server.Client()}
	if !s.Active(context.Background(), id) {
		t.Fatal("approved receipt refused")
	}
	state = "revoked"
	if s.Active(context.Background(), id) {
		t.Fatal("revoked receipt accepted")
	}
	state, returned = "approved", "other"
	if s.Active(context.Background(), id) {
		t.Fatal("mismatched receipt accepted")
	}
	if s.Active(context.Background(), "invalid") {
		t.Fatal("invalid id accepted")
	}
	s.resolve = func(context.Context) (string, error) { return "http://example.com:1234", nil }
	if s.Active(context.Background(), id) {
		t.Fatal("remote authority accepted")
	}
}
