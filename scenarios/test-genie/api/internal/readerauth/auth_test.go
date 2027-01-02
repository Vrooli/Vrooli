package readerauth

import (
	"encoding/json"
	"os"
	"testing"
)

func TestQualificationReadersMatchSetup(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/service-principals.json")
	if err != nil {
		t.Fatal(err)
	}
	var setup struct {
		Principals []struct {
			Name, Resource, Audience string
			Scopes                   []string
		}
	}
	if err := json.Unmarshal(raw, &setup); err != nil {
		t.Fatal(err)
	}
	for _, r := range []reader{Source, Artifact} {
		found := false
		for _, p := range setup.Principals {
			if p.Name != r.principal {
				continue
			}
			if found || p.Resource != r.resource || p.Audience != r.audience || len(p.Scopes) != 1 || p.Scopes[0] != r.scope {
				t.Fatalf("setup contract mismatch for %s", r.principal)
			}
			found = true
		}
		if !found {
			t.Fatalf("no setup declaration for %s", r.principal)
		}
	}
}
