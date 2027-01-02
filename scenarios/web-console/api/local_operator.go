package main

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/api-core/identity"
)

// Authentication is established by Web Console's shared auth middleware. The
// loopback peer check keeps this operator action on the local proxy boundary.
func localOperator(r *http.Request) (string, bool) {
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !principal.IsHuman() || !localOperatorTransport(r) || strings.TrimSpace(principal.Subject) == "" {
		return "", false
	}
	return principal.Subject, true
}

func localOperatorTransport(r *http.Request) bool {
	if r.TLS != nil {
		return false
	}
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || net.ParseIP(remote) == nil || !net.ParseIP(remote).IsLoopback() {
		return false
	}
	for _, header := range []string{"Forwarded", "Cf-Access-Jwt-Assertion", "CF-Connecting-IP", "X-Forwarded-For"} {
		for _, value := range r.Header.Values(header) {
			if header != "X-Forwarded-For" || !net.ParseIP(strings.TrimSpace(value)).IsLoopback() {
				return false
			}
		}
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) {
			return false
		}
	}
	return true
}

func canImportMachineToken(r *http.Request) bool {
	if _, ok := localOperator(r); !ok || !isWebConsoleSameOrigin(r) {
		return false
	}
	// GET requests often omit Origin. Still check the browser-facing authority.
	authority := r.Host
	if forwarded := r.Header.Values("X-Forwarded-Host"); len(forwarded) > 0 {
		if len(forwarded) != 1 {
			return false
		}
		authority = forwarded[0]
	}
	u, err := url.Parse("http://" + authority)
	return err == nil && u.Host == authority && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}

// Advertise the browser action only to verified operators on this host.
// Recheck on submission because identity and routing can change.
func machineStatus(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if canImportMachineToken(r) {
			w.Header().Set("X-Web-Console-Machine-Import", "allowed")
		}
		next(w, r)
	}
}

func machineImport(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !canImportMachineToken(r) {
			http.Error(w, "Local operator access required", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}
