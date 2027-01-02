package safeguards

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

func TestEverySafeguardSaysWhatThePersonGetsInPlainWords(t *testing.T) {
	paths, err := fs.Glob(Manifests, "*/safeguard.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no safeguard manifests found: %v", err)
	}
	technical := regexp.MustCompile(`(?i)systemd|kernel|daemon|cgroup`)
	names := map[string]string{}
	for _, path := range paths {
		data, err := fs.ReadFile(Manifests, path)
		if err != nil {
			t.Fatal(err)
		}
		var manifest struct {
			Plain hostreqspec.PlainWords `json:"plain"`
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if err := manifest.Plain.Validate(); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if word := technical.FindString(manifest.Plain.Name + " " + manifest.Plain.Line); word != "" {
			t.Errorf("%s: %q is not a word for a person who has never seen Vrooli", path, word)
		}
		if other, taken := names[manifest.Plain.Name]; taken {
			t.Errorf("%s and %s share the name %q", path, other, manifest.Plain.Name)
		}
		names[manifest.Plain.Name] = path
	}
}
