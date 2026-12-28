package deployments

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/serviceprincipal"
)

func TestCloudQualificationPrincipalMatchesSetup(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", serviceprincipal.DeclarationFile))
	if err != nil {
		t.Fatal(err)
	}
	declarations, err := serviceprincipal.ParseDeclarations(raw)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, d := range declarations {
		if d.Name != testGenieEvidencePrincipal {
			continue
		}
		if d.Resource != "test-genie" || d.Audience != testGenieEvidenceAudience || len(d.Scopes) != 1 || d.Scopes[0] != testGenieEvidenceScope {
			t.Fatalf("unexpected qualification principal %#v", d)
		}
		count++
	}
	if count != 1 {
		t.Fatalf("qualification principal declarations = %d", count)
	}
}
