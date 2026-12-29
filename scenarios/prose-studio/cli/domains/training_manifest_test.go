package domains

import (
	"os"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

// Custom commands run through trainingRequest. CLI Health reads the manifest
// instead, so a working handler can leave every guide to that command broken.
func TestTrainingManifestMatchesOperations(t *testing.T) {
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var check func(string, cliapp.ManifestGroup)
	check = func(path string, g cliapp.ManifestGroup) {
		for _, c := range g.Commands {
			op := path + " " + c.Name
			route, ok := trainingOps[op]
			if !ok {
				t.Errorf("%q has no training handler", op)
				continue
			}
			seen[op] = true
			if got, want := len(c.Positionals), strings.Count(route, "#"); got != want {
				t.Errorf("%q has %d documented IDs, handler requires %d", op, got, want)
			}
		}
		for _, next := range g.Groups {
			check(path+" "+next.Name, next)
		}
	}
	for _, g := range manifest.Groups {
		switch g.Name {
		case "corpus", "training", "voice":
			check(g.Name, g)
		}
	}
	for op := range trainingOps {
		if !seen[op] {
			t.Errorf("%q missing from CLI manifest", op)
		}
	}
}
