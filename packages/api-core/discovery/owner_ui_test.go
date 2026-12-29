package discovery

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestOwnerUIResolver(t *testing.T) {
	resolver := NewResolver(ResolverConfig{CommandRunner: func(context.Context, string, ...string) ([]byte, error) { return []byte("22054\n"), nil }})
	orig := isExposedViaTunnel
	defer func() { isExposedViaTunnel = orig }()
	public := "https://vault.example.test/base"
	isExposedViaTunnel = func(_ context.Context, _, scenario string) (string, bool) {
		return public, scenario == "secrets-manager"
	}
	for _, tc := range []struct{ host, referer, want string }{
		{"localhost:8000", "", "http://localhost:22054"},
		{"192.168.1.2:8000", "", "http://192.168.1.2:22054"},
		{"console.example.test", "", public},
		{"localhost:8000", "https://console.example.test/", public},
	} {
		req := httptest.NewRequest("GET", "http://localhost/", nil)
		req.Header.Set("X-Forwarded-Host", tc.host)
		req.Header.Set("Referer", tc.referer)
		got, err := resolver.OwnerUIResolver(req)(req.Context(), "secrets-manager")
		if err != nil || got != tc.want {
			t.Errorf("%+v got %q, %v", tc, got, err)
		}
	}
	req := httptest.NewRequest("GET", "https://remote.example.test/", nil)
	for _, public = range []string{"", "http://localhost:22054", "https://user@example.test"} {
		if got, err := resolver.OwnerUIResolver(req)(req.Context(), "secrets-manager"); err == nil || got != "" {
			t.Errorf("unexpected fallback %q", got)
		}
	}
}
