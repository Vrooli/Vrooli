package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

func TestComputeDesktopSessionIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local")
	if err := os.WriteFile(path, []byte("fixture-session"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, mode, remote, token string
		want                      bool
	}{
		{"desktop", "personal_local", "127.0.0.1:1234", "fixture-session", true},
		{"default", "", "[::1]:1234", "fixture-session", true},
		{"remote", "", "192.0.2.1:1234", "fixture-session", false},
		{"wrong", "", "127.0.0.1:1234", "wrong", false},
		{"shared", "shared", "127.0.0.1:1234", "fixture-session", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"VROOLI_AUTH_LOCAL_TOKEN_FILE": path, "VROOLI_AUTH_MODE": tc.mode}
			cfg, err := authn.WithDesktopSessionFromEnvironment(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "/", nil)
			req.RemoteAddr = tc.remote
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
			p, err := cfg.Authenticate(context.Background(), req)
			if got := err == nil && p.IsHuman() && p.Source == identity.SourcePersonalLocal; got != tc.want {
				t.Fatalf("verified = %t, want %t, error %v", got, tc.want, err)
			}
		})
	}
}
