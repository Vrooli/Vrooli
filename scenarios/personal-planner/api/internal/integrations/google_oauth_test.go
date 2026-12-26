package integrations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGoogleOAuthRequiresExactReadOnlyScope(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantGrant bool
	}{
		{"read-only", http.StatusOK, fmt.Sprintf(`{"access_token":"synthetic-grant","scope":%q,"token_type":"Bearer"}`, GoogleReadOnlyScope), true},
		{"missing scope", http.StatusOK, `{"access_token":"synthetic-grant","token_type":"Bearer"}`, false},
		{"expanded scope", http.StatusOK, fmt.Sprintf(`{"access_token":"synthetic-grant","scope":%q,"token_type":"Bearer"}`, GoogleReadOnlyScope+" https://www.googleapis.com/auth/calendar"), false},
		{"revoked", http.StatusBadRequest, `{"error":"invalid_grant","error_description":"internal-provider-detail"}`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.ParseForm() != nil ||
					r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "synthetic-refresh" ||
					r.PostForm.Get("client_secret") != "synthetic-client-secret" || r.URL.RawQuery != "" {
					t.Error("OAuth exchange sent an unexpected request")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			value, err := exchangeGoogleGrant(context.Background(), server.Client(), server.URL, "synthetic-client", "synthetic-client-secret", "synthetic-refresh")
			if tc.wantGrant {
				if err != nil || value != "synthetic-grant" {
					t.Fatalf("read-only OAuth exchange failed: %v", err)
				}
				return
			}
			if value != "" || !errors.Is(err, ErrProviderReauth) {
				t.Fatalf("unsafe grant was not refused: %v", err)
			}
		})
	}
}
