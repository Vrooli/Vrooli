package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/vrooli/api-core/discovery"
)

// Never derive authority from the embedding page, request origin or host.
func portalOriginsHandler(w http.ResponseWriter, r *http.Request) {
	port, err := discovery.ResolveScenarioPort(r.Context(), "portal", discovery.UIPortKey)
	if err != nil {
		port = 0
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(portalOrigins(port, os.Getenv("WEB_CONSOLE_PORTAL_ORIGINS")))
}

func portalOrigins(port int, configured string) []string {
	origins := []string{}
	if port > 0 && port <= 65535 {
		for _, host := range []string{"127.0.0.1", "localhost", "[::1]"} {
			origins = append(origins, fmt.Sprintf("http://%s:%d", host, port))
		}
	}
	for _, entry := range strings.Split(configured, ",") {
		origin := strings.TrimSuffix(strings.TrimSpace(entry), "/")
		u, err := url.Parse(origin)
		if err == nil && u.Scheme == "https" && u.Hostname() != "" && !strings.Contains(u.Host, "*") && origin == "https://"+u.Host {
			origins = append(origins, origin)
		}
	}
	return origins
}
