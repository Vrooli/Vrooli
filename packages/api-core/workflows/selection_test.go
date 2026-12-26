package workflows

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestObserverSelectionDigestBindsReviewedSourcesAndRefusesUnsafeMembers(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample")
	const a, b = "bas/cases/a.json", "bas/cases/b.json"
	const valid = `{"metadata":{"execution_mode":"observer"},"nodes":[{"id":"read","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":50}}}]}`
	put(t, root, a, valid)
	put(t, root, b, valid)
	scan := func() *ScenarioWorkflowCatalog {
		c, err := ScanScenario(root)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	catalog := scan()
	first, err := ObserverSelectionDigest(catalog, []string{b, a})
	if err != nil || !strings.HasPrefix(first, "sha256:") {
		t.Fatalf("digest %q: %v", first, err)
	}
	if second, err := ObserverSelectionDigest(catalog, []string{a, b}); err != nil || second != first {
		t.Fatalf("request order changed execution identity: %s, %v", second, err)
	}
	for _, paths := range [][]string{nil, {a, a}, {a, "bas/cases/missing.json"}, {a, "bas/cases/../a.json"}, {a, "bas/flows/x.json"}, make([]string, MaxObserverCases+1)} {
		if _, err := ObserverSelectionDigest(catalog, paths); err == nil {
			t.Fatalf("accepted %v", paths)
		}
	}
	put(t, root, a, valid+"\n")
	if second, err := ObserverSelectionDigest(scan(), []string{a, b}); err != nil || second == first {
		t.Fatalf("edit not observed: %v", err)
	}
	for _, bad := range []string{
		strings.Replace(valid, "observer", "mutating", 1),
		strings.Replace(valid, `"execution_mode":"observer"`, `"execution_mode":"observer","labels":{"seed":"draft"}`, 1),
		strings.Replace(valid, `"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":50}`, `"type":"ACTION_TYPE_CLICK","click":{"selector":"#save"}`, 1),
		strings.Replace(valid, `"execution_mode":"observer"`, `"execution_mode":"observer","labels":{"routed_isolation":"true"}`, 1),
	} {
		put(t, root, a, bad)
		if _, err := ObserverSelectionDigest(scan(), []string{a, b}); err == nil {
			t.Fatalf("accepted unsafe member: %s", bad)
		}
	}
}
