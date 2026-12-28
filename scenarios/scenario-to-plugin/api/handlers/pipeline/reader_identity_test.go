package pipeline

import (
	"github.com/vrooli/api-core/serviceprincipal"
	"os"
	"path/filepath"
	"testing"
)

// Matching declarations let Scenario Authenticator discover the exact
// request. Issuance is independently governed by its operator policy.
func TestDeclaredDeploymentReaderMatchesGate(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("../../..", serviceprincipal.DeclarationFile))
	if err != nil {
		t.Fatal(err)
	}
	declarations, err := serviceprincipal.ParseDeclarations(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range declarations {
		if d.Name != deploymentReader.Principal(deploymentSource) {
			continue
		}
		if d.Resource != "deployment-manager" || d.Audience != deploymentReader.Audience || d.Audience != "scenario-authenticator:deployment-manager" || len(d.Scopes) != 1 || d.Scopes[0] != "deployment-manager:read" || d.Scopes[0] != deploymentReader.Scope || serviceprincipal.CredentialIdentity(d.Name, d.Resource) != deploymentReader.CredentialIdentity(deploymentSource) {
			t.Fatalf("mismatched deployment reader: %+v", d)
		}
		return
	}
	t.Fatal("no matching read-only release principal")
}
