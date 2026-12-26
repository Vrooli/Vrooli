package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"secrets-manager-api/internal/secrets"
)

func TestRetiredSecurityAndDeploymentSurfacesAreAbsent(t *testing.T) {
	router := newAPIServer(nil, logger).routes()
	for _, path := range []string{"deployment/secrets/demo", "security/compliance", "security/vulnerabilities", "campaigns", "orientation", "files/content"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/"+path, nil))
		if w.Code != 404 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
	for _, schema := range []string{secrets.Schema(), secrets.DesktopSchema()} {
		for _, name := range []string{"secret_deployment_strategies", "deployment_campaigns", "security_vulnerabilities", "security_scan_runs", "pii_watchlist"} {
			if strings.Contains(schema, name) {
				t.Errorf("fresh vault creates %s", name)
			}
		}
	}
}
