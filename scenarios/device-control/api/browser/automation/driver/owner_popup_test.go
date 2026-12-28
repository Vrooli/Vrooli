package driver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOwnerPopupAuthorityCannotBeSuppliedByHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Seen", r.Header.Get("X-Bas-Owner-Popup"))
	}))
	defer server.Close()
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		suffix string
		owner  bool
		want   string
	}{
		{"/extensions/action", false, ""},
		{"/extensions/action", true, "1"},
		{"/extensions/load", true, ""},
	} {
		ctx := t.Context()
		if tc.owner {
			ctx = WithOwnerPopup(ctx)
		}
		resp, err := client.SessionRouteRequest(ctx, "session", "owner", "lease", http.MethodPost, tc.suffix, nil, http.Header{"X-Bas-Owner-Popup": {"1"}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Seen"); got != tc.want {
			t.Errorf("%+v got %q", tc, got)
		}
	}
}
