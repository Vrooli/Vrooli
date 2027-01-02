package signin

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
	authconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/auth/authv1connect"
)

func TestOnlyKnownAddressesCanLookWithoutProof(t *testing.T) {
	t.Setenv("PORTAL_HOME_HOST", "portal.home.example")
	machine, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{
		"localhost", "LOCALHOST:4242", "127.0.0.2", "[::1]:44000", "[::ffff:127.0.0.1]",
		"192.168.77.5:8080", "10.1.2.3", "172.16.0.1", "[fd00::23]", "[fe80::4]",
		machine, machine + ".local", "PORTAL.HOME.EXAMPLE:8443",
	} {
		if !homeAddress(host) {
			t.Errorf("home address refused: %q", host)
		}
	}
	for _, host := range []string{
		"", "unknown.example", "unknown.example:8080", "192.168.77.5.example", "localhost.example",
		"portal.home.example.example", "192.0.2.17:5010", "[2001:db8::1]", "localhost:65536",
		"anything@localhost", "localhost/", "localhost?name=example", "localhost,127.0.0.1",
	} {
		if homeAddress(host) {
			t.Errorf("unknown address accepted: %q", host)
		}
	}
}

func TestAskForTheOriginalPageEvenBehindAnotherServer(t *testing.T) {
	for name, headers := range map[string]http.Header{
		"multiple names":   {"X-Forwarded-Host": {"localhost:44000", "unknown.example"}},
		"comma list":       {"X-Forwarded-Host": {"unknown.example, localhost:44000"}},
		"multiple origins": {"Origin": {"http://localhost", "https://unknown.example"}},
		"not a web page":   {"Origin": {"file://localhost"}},
		"user info":        {"Origin": {"http://user@localhost"}},
		"a path":           {"Origin": {"https://localhost/page"}},
		"opaque page":      {"Origin": {"null"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "http://localhost/", nil)
			r.RemoteAddr = "127.0.0.1:44000"
			r.Header = headers
			if madeHere(r) || atHome(r) {
				t.Error("an unknown page counted as local")
			}
		})
	}
}

func TestAddressChecksUseTheCurrentProof(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "guest", Verified: true}
	guard := RequireAddress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		name, method, path string
		status             identity.Status
		want               int
	}{
		{"signed guest", "GET", "/", identity.Status{Authenticated: true, Principal: principal}, 204},
		{"stale principal", "GET", "/", identity.Status{Principal: principal}, 401},
		{"no proof", "POST", "/", identity.Status{Authenticated: true}, 401},
		{"probe", "GET", "/health", identity.Status{}, 204},
		{"API probe", "GET", "/api/v1/health", identity.Status{}, 204},
		{"sign-in", "POST", authconnect.AuthServiceLoginProcedure, identity.Status{}, 204},
		{"similar path", "GET", "/health/details", identity.Status{}, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "https://unknown.example"+tc.path, nil)
			ctx := identity.WithPrincipal(r.Context(), principal)
			w := httptest.NewRecorder()
			guard.ServeHTTP(w, r.WithContext(identity.WithStatus(ctx, tc.status)))
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d", w.Code, tc.want)
			}
			if w.Code == http.StatusUnauthorized && (w.Header().Get("Cache-Control") != "no-store" ||
				!strings.Contains(w.Body.String(), ErrUnknownAddress.Error()) || strings.Contains(w.Body.String(), r.Host)) {
				t.Errorf("unexpected refusal: %s", w.Body)
			}
		})
	}
}

// Connect and gRPC-Web can return HTTP 200 on a refused stream. Check the
// protocol error too, and prove that the application never saw the request.
func TestUnknownPageCannotOpenAStream(t *testing.T) {
	for _, media := range []string{"application/connect+proto", "application/connect+json", "application/grpc-web+proto"} {
		t.Run(media, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://localhost/watch", nil)
			r.Header.Set("Content-Type", media)
			r.Header.Set("X-Forwarded-Host", "unknown.example")
			w := httptest.NewRecorder()
			RequireAddress(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("the request reached the application")
			})).ServeHTTP(w, r)
			if media == "application/grpc-web+proto" {
				if got := w.Header().Get("Grpc-Status"); got != "16" {
					t.Errorf("expected unauthenticated, got %q", got)
				}
			} else if !strings.Contains(w.Body.String(), `"unauthenticated"`) {
				t.Errorf("stream ended without an authentication error: %q", w.Body.String())
			}
		})
	}
}
