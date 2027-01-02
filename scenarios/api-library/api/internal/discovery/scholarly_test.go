package discovery

import (
	"maps"
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

// Cross-check the owner manifest. New operations require an explicit
// directory review before they may appear as public commands.
func TestScholarlyDiscoveryMatchesWebSearch(t *testing.T) {
	raw, err := os.ReadFile("../../../../web-search/cli/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, g := range manifest.Groups {
		if g.Name != "scholarly" {
			continue
		}
		for _, c := range g.Commands {
			if c.Governance.Effect != "read" || c.Name != "papers" && c.Name != "lemmas" {
				continue
			}
			for _, f := range c.Flags {
				if f.Name == "provider" {
					for _, v := range f.Values {
						want[v] = c.Name
					}
				}
			}
		}
	}
	out, err := Search("source:scholarly trust:built-in public keyless research")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range out.Results {
		if e.Scope != "" || e.PublicMCP != "" || e.BoundSearch || e.ProviderCheck != "" {
			t.Fatalf("unexpected setup on %s", e.ID)
		}
		got[e.ID] = e.Scholarly
	}
	if len(got) == 0 || len(got) != len(out.Results) || !maps.Equal(got, want) {
		t.Fatalf("catalog %v and Web Search %v diverged", got, want)
	}
}
