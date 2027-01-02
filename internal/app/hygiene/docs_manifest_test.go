package hygiene

import (
	"path/filepath"
	"testing"
)

func TestArtifactResidueHonorsOnlyDeclaredDocs(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "docs/manifest.json"), `{"version":"1","title":"Docs","sections":[{"documents":[{"path":"reports/index.md"}]}],"supportingFiles":["policy.json"]}`)
	writeFile(t, filepath.Join(root, "scenarios/demo/docs/manifest.json"), `{"version":"2","title":"Demo","documents":[{"path":"reports/design.md"}]}`)
	writeFile(t, filepath.Join(root, "scenarios/broken/docs/manifest.json"), `{"title":`)
	files := map[string]string{}
	for _, path := range []string{"docs/manifest.json", "docs/policy.json", "docs/reports/index.md", "scenarios/demo/docs/manifest.json", "scenarios/demo/docs/reports/design.md", "scenarios/demo/docs/policy.json", "scenarios/broken/docs/manifest.json"} {
		files[path] = statusUntracked
	}
	got := detectArtifactResidue(root, files)
	if len(got) != 2 || got[0] != "scenarios/broken/docs/manifest.json" || got[1] != "scenarios/demo/docs/policy.json" {
		t.Fatalf("unexpected residue: %v", got)
	}
}
