package main

import "testing"

func securityTestFile(relative, content string) securityHeadersGoFile {
	return securityHeadersGoFile{path: relative, relative: relative, content: content}
}

func TestProvesCentralSecurityHeadersSharedWrapperPatterns(t *testing.T) {
	tests := []struct {
		name  string
		files []securityHeadersGoFile
	}{
		{
			name: "personal planner config helper returned to main",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
	apiserver "github.com/vrooli/api-core/server"
)
func plannerServerConfiguration(handler http.Handler) apiserver.Config {
	out := apiserver.Config{}
	out.Handler = apihttp.SecurityHeaders(out.Handler)
	return out
}
func main() {
	serverConfig := plannerServerConfiguration(nil)
	serverConfig.Cleanup = nil
	if err := apiserver.Run(serverConfig); err != nil {
		panic(err)
	}
}
`),
			},
		},
		{
			name: "server package helper returns composed handler to main",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	demo "demo/internal/server"
	apiserver "github.com/vrooli/api-core/server"
)
func main() {
	handler := demo.NewHTTPHandler()
	if err := apiserver.Run(apiserver.Config{Handler: handler}); err != nil {
		panic(err)
	}
}
`),
				securityTestFile("api/internal/server/server.go", `package server
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func NewHTTPHandler() http.Handler {
	handler := http.NewServeMux()
	return apihttp.SecurityHeaders(handler)
}
`),
			},
		},
		{
			name: "direct net http listen wrapper",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func main() {
	mux := http.NewServeMux()
	http.ListenAndServe(":8080", apihttp.SecurityHeaders(mux))
}
`),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if !provesCentralSecurityHeaders(tc.files) {
				t.Fatal("expected proven central security headers")
			}
		})
	}
}

func TestProvesCentralSecurityHeadersRejectsUnprovenScope(t *testing.T) {
	tests := []struct {
		name  string
		files []securityHeadersGoFile
	}{
		{
			name: "unwrapped server",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import "net/http"
func main() { http.ListenAndServe(":8080", http.NewServeMux()) }
`),
			},
		},
		{
			name: "merely imported package",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func main() {
	http.ListenAndServe(":8080", http.NewServeMux())
}
`),
			},
		},
		{
			name: "comment and string fixture only",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
// apihttp.SecurityHeaders(handler)
func main() {
	_ = "apihttp.SecurityHeaders(handler) w.Header().Set(\"X-Frame-Options\", \"DENY\")"
	http.ListenAndServe(":8080", http.NewServeMux())
}
`),
			},
		},
		{
			name: "unmounted local helper",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import "net/http"
func main() { http.ListenAndServe(":8080", http.NewServeMux()) }
`),
				securityTestFile("api/internal/httpmw/security.go", `package httpmw
import "net/http"
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-XSS-Protection", "0")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}
`),
			},
		},
		{
			name: "unrelated router wrapped while bound handler is raw",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func main() {
	raw := http.NewServeMux()
	_ = apihttp.SecurityHeaders(http.NewServeMux())
	http.ListenAndServe(":8080", raw)
}
`),
			},
		},
		{
			name: "second unprotected server",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func main() {
	protect := apihttp.SecurityHeaders(http.NewServeMux())
	http.ListenAndServe(":8080", protect)
	go http.ListenAndServe(":8081", http.NewServeMux())
}
`),
			},
		},
		{
			name: "second unprotected server in helper",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func main() {
	http.ListenAndServe(":8080", apihttp.SecurityHeaders(http.NewServeMux()))
	go serveAdmin()
}
func serveAdmin() { http.ListenAndServe(":8081", http.NewServeMux()) }
`),
			},
		},
		{
			name: "conditional wrapper unresolved",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func main() {
	handler := http.NewServeMux()
	if true {
		handler = apihttp.SecurityHeaders(handler)
	}
	http.ListenAndServe(":8080", handler)
}
`),
			},
		},
		{
			name: "raw handler return unresolved",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func build() http.Handler {
	h := http.NewServeMux()
	_ = apihttp.SecurityHeaders(h)
	return h
}
func main() { http.ListenAndServe(":8080", build()) }
`),
			},
		},
		{
			name: "mounted local middleware unresolved fails closed",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	"demo/internal/httpmw"
)
func main() { http.ListenAndServe(":8080", httpmw.SecurityHeaders(http.NewServeMux())) }
`),
				securityTestFile("api/internal/httpmw/security.go", `package httpmw
import "net/http"
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-XSS-Protection", "0")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}
`),
			},
		},
		{
			name: "test fixture wrapper does not protect production",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import "net/http"
func main() { http.ListenAndServe(":8080", http.NewServeMux()) }
`),
				securityTestFile("api/main_test.go", `package main
import (
	"net/http"
	"github.com/vrooli/api-core/apihttp"
)
func TestFixture() { _ = apihttp.SecurityHeaders(http.NewServeMux()) }
`),
				securityTestFile("api/testdata/fixture.go", `package fixture
import "net/http"
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-XSS-Protection", "0")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}
`),
			},
		},
		{
			name: "unwrapped config field",
			files: []securityHeadersGoFile{
				securityTestFile("api/main.go", `package main
import (
	"net/http"
	apiserver "github.com/vrooli/api-core/server"
)
func main() {
	handler := http.NewServeMux()
	cfg := apiserver.Config{Handler: handler}
	apiserver.Run(cfg)
}
`),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if provesCentralSecurityHeaders(tc.files) {
				t.Fatal("unproven scope must keep unresolved missing-hardening flags")
			}
		})
	}
}

func TestFilterCreditedSecurityHeadersViolationsPreservesDangerAndOtherFindings(t *testing.T) {
	violations := []StandardsViolation{
		{ScenarioName: "hardened", Type: "security_headers", Severity: "high", Description: "Missing security headers: X-Frame-Options"},
		{ScenarioName: "hardened", Type: "security_headers", Severity: "critical", Description: "Insecure CORS configuration: wildcard origin with credentials enabled"},
		{ScenarioName: "hardened", Type: "security_headers", Severity: "high", Description: "Other high finding"},
		{ScenarioName: "hardened", Type: "security_headers", Severity: "medium", Description: "Missing security headers: X-Frame-Options"},
		{ScenarioName: "raw", Type: "security_headers", Severity: "high", Description: "Missing security headers: X-Frame-Options"},
	}

	filtered := filterCreditedSecurityHeadersViolations(violations, map[string]bool{"hardened": true})
	if len(filtered) != 4 {
		t.Fatalf("expected only central missing hardening to be credited, got %d findings: %#v", len(filtered), filtered)
	}
	foundDanger := false
	for _, violation := range filtered {
		if violation.ScenarioName == "hardened" && violation.Severity == "critical" {
			foundDanger = true
		}
		if violation.ScenarioName == "hardened" && violation.Severity == "high" && violation.Description == "Missing security headers: X-Frame-Options" {
			t.Fatal("credited central missing hardening should be dropped")
		}
	}
	if !foundDanger {
		t.Fatal("critical wildcard CORS finding must survive central header credit")
	}
}

// A protected main listener cannot confer its policy on auxiliary servers,
// earlier returns, or a handler reassigned on just one branch.
func TestSecurityHeaderCreditNeedsOnePolicyOnEveryPath(t *testing.T) {
	for name, body := range map[string]string{
		"other_listener": `func main() {
    http.ListenAndServe(":80", apihttp.SecurityHeaders(http.NewServeMux()))
    srv := &http.Server{Handler: http.NewServeMux()}
    srv.ListenAndServe()
  }`,
		"early_return": `func route(partial bool) http.Handler {
    if partial { return http.NewServeMux() }
    return apihttp.SecurityHeaders(http.NewServeMux())
  }
  func main() { http.ListenAndServe(":80", route(true)) }`,
		"conditional_replacement": `func serve(raw bool) http.Handler {
    h := apihttp.SecurityHeaders(http.NewServeMux())
    if raw { h = http.NewServeMux() }
    return h
  }
  func main() { http.ListenAndServe(":80", serve(true)) }`,
		"shadow": `func main() {
    apihttp := newOtherPolicy()
    http.ListenAndServe(":80", apihttp.SecurityHeaders(http.NewServeMux()))
  }`,
	} {
		t.Run(name, func(t *testing.T) {
			src := securityTestFile("api/main.go", "package main\nimport (\"net/http\"; \"github.com/vrooli/api-core/apihttp\")\n"+body)
			if provesCentralSecurityHeaders([]securityHeadersGoFile{src}) {
				t.Fatal("an unresolved server or branch received credit")
			}
		})
	}
}
