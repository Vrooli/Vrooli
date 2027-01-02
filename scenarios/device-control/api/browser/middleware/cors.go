package middleware

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
)

type CorsConfig struct {
	AllowedOrigins []string
}

var (
	corsConfigCache     CorsConfig
	corsConfigCacheOnce sync.Once
)

func GetCachedCorsConfig() CorsConfig {
	corsConfigCacheOnce.Do(func() {
		corsConfigCache = resolveAllowedOrigins()
	})
	return corsConfigCache
}

// ResetCorsConfigForTesting resets the CORS config cache for testing purposes
// This function should ONLY be called from tests
func ResetCorsConfigForTesting() {
	corsConfigCacheOnce = sync.Once{}
	corsConfigCache = CorsConfig{}
}

func resolveAllowedOrigins() CorsConfig {
	envSources := []string{
		os.Getenv("CORS_ALLOWED_ORIGINS"),
		os.Getenv("ALLOWED_ORIGINS"),
		os.Getenv("CORS_ALLOWED_ORIGIN"),
	}

	raw := ""
	for _, val := range envSources {
		if strings.TrimSpace(val) != "" {
			raw = val
			break
		}
	}

	if raw != "" {
		parts := strings.Split(raw, ",")
		origins := make([]string, 0, len(parts))
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			if trimmed == "*" {
				// Credentials and wildcard origins are incompatible and unsafe.
				// Ignore the wildcard rather than widening an authenticated API.
				continue
			}
			origins = append(origins, trimmed)
		}
		return CorsConfig{AllowedOrigins: origins}
	}

	// Default safe origins include lifecycle-managed UI and App Monitor proxy
	uiPort := strings.TrimSpace(os.Getenv("UI_PORT"))
	defaults := []string{"https://app-monitor.itsagitime.com", "null"}
	if uiPort != "" {
		defaults = append(defaults,
			fmt.Sprintf("http://localhost:%s", uiPort),
			fmt.Sprintf("http://127.0.0.1:%s", uiPort),
		)
	} else {
		defaults = append(defaults, "http://localhost:3000", "http://127.0.0.1:3000")
	}

	return CorsConfig{AllowedOrigins: defaults}
}

func CorsMiddleware(log *logrus.Logger) func(http.Handler) http.Handler {
	return CorsWithSelectedTab(log, "")
}

// The approved extension can reach only the pairing and lease endpoints.
// Their handlers independently validate the code, tab consent and socket ticket.
func CorsWithSelectedTab(log *logrus.Logger, extensionOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The private bridge already verifies its random port, same-origin
			// metadata and a short-lived session cookie before using this socket.
			// A header on a network request cannot manufacture this role.
			if localhttp.IsPersonalBrowser(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}
			cfg := GetCachedCorsConfig()
			origin := strings.TrimSpace(r.Header.Get("Origin"))

			w.Header().Add("Vary", "Origin")

			if origin != "" {
				bridge := extensionOrigin != "" && origin == extensionOrigin &&
					((r.URL.Path == "/api/v1/browser/bridge/pair" && (r.Method == "POST" || r.Method == "OPTIONS")) ||
						(r.URL.Path == "/api/v1/browser/bridge/socket" && r.Method == "GET"))
				if bridge || isOriginAllowed(origin, cfg.AllowedOrigins) {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				} else {
					log.WithFields(logrus.Fields{
						"origin":          origin,
						"allowed_origins": strings.Join(cfg.AllowedOrigins, ","),
					}).Warn("Rejected CORS request from unauthorized origin")
					http.Error(w, "Origin not allowed", http.StatusForbidden)
					return
				}
			}

			// Set common headers when CORS is active
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
			if acrh := r.Header.Get("Access-Control-Request-Headers"); acrh != "" {
				w.Header().Set("Access-Control-Allow-Headers", acrh)
			} else {
				w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-CSRF-Token, X-Requested-With")
			}
			w.Header().Set("Access-Control-Expose-Headers", "Link")
			w.Header().Set("Access-Control-Max-Age", strconv.Itoa(config.Load().HTTP.CORSMaxAge))

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func isOriginAllowed(origin string, allowed []string) bool {
	for _, allowedOrigin := range allowed {
		if strings.EqualFold(allowedOrigin, origin) {
			return true
		}
	}
	return false
}
