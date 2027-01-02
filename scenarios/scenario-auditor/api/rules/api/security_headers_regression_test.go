package api

import (
	"strings"
	"testing"
)

func securityHeaderMessages(violations []Violation) []string {
	msgs := make([]string, 0, len(violations))
	for _, v := range violations {
		msgs = append(msgs, v.Message)
	}
	return msgs
}

func TestSecurityHeaders_SameOriginDefaultNoCORSIsClean(t *testing.T) {
	src := `package x
import "net/http"
func H(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-XSS-Protection", "0")
	w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	w.Write([]byte("ok"))
}
`
	got, err := (&SecurityHeadersRule{}).Check(src, "api/handlers/thing.go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("same-origin response with baseline headers must be clean, got %v", securityHeaderMessages(got))
	}
}

func TestSecurityHeaders_MissingHardeningStillMandatoryWithoutCORS(t *testing.T) {
	src := `package x
import "net/http"
func H(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write([]byte("ok"))
}
`
	got, err := (&SecurityHeadersRule{}).Check(src, "api/handlers/thing.go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected one missing hardening violation, got %v", securityHeaderMessages(got))
	}
	v := got[0]
	if v.RuleID != "security_headers" || v.Severity != "high" {
		t.Fatalf("unexpected violation identity: %+v", v)
	}
	want := "Missing security headers: X-XSS-Protection, Strict-Transport-Security"
	if v.Message != want {
		t.Fatalf("message = %q, want %q", v.Message, want)
	}
	if strings.Contains(v.Message, "CORS") {
		t.Fatalf("missing hardening message must not mention CORS: %q", v.Message)
	}
}

func TestSecurityHeaders_WildcardCredentialsCriticalWithCentralizedHeaders(t *testing.T) {
	src := `package x
import "net/http"
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "0")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}
func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		next.ServeHTTP(w, r)
	})
}
`
	got, err := (&SecurityHeadersRule{}).Check(src, "api/middleware/cors.go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected only the critical wildcard credentials violation, got %v", securityHeaderMessages(got))
	}
	v := got[0]
	if v.RuleID != "security_headers" || v.Severity != "critical" {
		t.Fatalf("unexpected violation identity: %+v", v)
	}
	want := "Insecure CORS configuration: wildcard origin with credentials enabled"
	if v.Message != want {
		t.Fatalf("message = %q, want %q", v.Message, want)
	}
}

func TestSecurityHeaders_HeaderOnlyDelegatingMiddlewareFlagsMissingHardening(t *testing.T) {
	src := `package x
import "net/http"
func Headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
`
	got, err := (&SecurityHeadersRule{}).Check(src, "api/middleware/headers.go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected one missing hardening violation, got %v", securityHeaderMessages(got))
	}
	want := "Missing security headers: X-Frame-Options, X-Content-Type-Options, X-XSS-Protection, Strict-Transport-Security"
	if got[0].Message != want {
		t.Fatalf("message = %q, want %q", got[0].Message, want)
	}
}

func TestSecurityHeaders_WildcardWithoutCredentialsIsNotCritical(t *testing.T) {
	src := `package x
import "net/http"
func H(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-XSS-Protection", "0")
	w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	w.Write([]byte("ok"))
}
`
	got, err := (&SecurityHeadersRule{}).Check(src, "api/handlers/thing.go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("wildcard origin without credentials must not be critical, got %v", securityHeaderMessages(got))
	}
}
