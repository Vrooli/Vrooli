package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"net/http"
	"strings"
	"testing"
)

func TestV2ReadModelsDegradeWhenCatalogRootIsAbsent(t *testing.T) {
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	server := New(fakecomputer.Auth())
	for _, path := range []string{"/vrooli.vrooli_onboarding.v1.host.HostService/ListHostRequirements"} {
		w := doPost(t, server, path, `{"target":"local"}`)
		if w.Code != http.StatusInternalServerError || !strings.Contains(strings.ToLower(w.Body.String()), "catalog") {
			t.Fatalf("POST %s = %d %s", path, w.Code, w.Body.String())
		}
	}
}
