package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/serviceprincipal"
)

func TestDesktopCandidatePrincipalsMatchRegisteredAudience(t *testing.T) {
	var issuer struct {
		Environment map[string]string `json:"environment"`
	}
	b, err := os.ReadFile(filepath.Join("..", ".vrooli", "service.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &issuer); err != nil {
		t.Fatal(err)
	}
	const resource = "scenario-to-desktop"
	audience := parseResourceAudiences(issuer.Environment["VROOLI_AUTH_RESOURCE_AUDIENCES"])[resource]
	if audience != "scenario-authenticator:"+resource {
		t.Fatalf("missing dedicated audience for %s", resource)
	}
	for _, tc := range []struct{ consumer, principal, scope string }{
		{"deployment-manager", "deployment-manager-scenario-to-desktop-candidate-builder", "scenario-to-desktop:candidate-artifacts:write"},
		{"test-genie", "test-genie-s2d-artifact-reader", "scenario-to-desktop:read"},
	} {
		b, err := os.ReadFile(filepath.Join("..", "..", tc.consumer, serviceprincipal.DeclarationFile))
		if err != nil {
			t.Fatal(err)
		}
		principals, err := serviceprincipal.ParseDeclarations(b)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range principals {
			if p.Name == tc.principal {
				found = p.Resource == resource && p.Audience == audience && len(p.Scopes) == 1 && p.Scopes[0] == tc.scope
			}
		}
		if !found {
			t.Errorf("missing exact desktop grant for %s", tc.principal)
		}
	}
}
