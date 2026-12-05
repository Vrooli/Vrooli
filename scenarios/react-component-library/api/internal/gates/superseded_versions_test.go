package gates

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// releaseHistoryGates are the gates whose subject IS released history: they
// exist to catch an immutable release that changed. Every other gate judges the
// versions that can still change, because a finding on an earlier release can
// only be fixed by a new version and belongs to the version that supersedes it.
var releaseHistoryGates = map[string]string{
	"released-version-immutable": "compares each released version with the hash recorded when it was released",
}

// releaseHistoryFindings are lifecycle findings that are about an earlier
// version directory existing at all, not about what its files say.
var releaseHistoryFindings = map[string]bool{
	"catalog.evicted_version_materialized": true,
}

var libraryVersionDirRE = regexp.MustCompile(`(library/[^/]+/[^/]+/versions/[^/]+)/`)
var versionOfFileRE = regexp.MustCompile(`versions/([^/]+)/`)

// supersededVersionOf returns the version directory a finding's file sits in
// when that version is an earlier release, or "".
func supersededVersionOf(root, file string) string {
	match := libraryVersionDirRE.FindStringSubmatch(filepath.ToSlash(file))
	if match == nil {
		return ""
	}
	versionDir := match[1]
	if isAuthoredVersion(filepath.Join(root, "scenarios", "react-component-library", filepath.FromSlash(versionDir), "x")) {
		return ""
	}
	return versionDir
}

// writeSupersededFixture lays out one asset whose every version carries the
// same three defects (a catalog-owned @description header, an import of a
// version that does not exist, a file outside the canonical version shape):
// 1.0.0 is an earlier release, 1.1.0 the latest, 1.2.0-draft.1 the open draft.
func writeSupersededFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	policy, err := os.ReadFile(filepath.Join(liveRoot(t), "scenarios", "react-component-library", "catalog", "version-shape.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalogDir := filepath.Join(root, "scenarios", "react-component-library", "catalog")
	if err := os.MkdirAll(catalogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogDir, "version-shape.json"), policy, 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, root, "components", "Widget", `{"libraryId":"react-component-library:Widget","catalogId":"components.widget","latest":"1.1.0","draft":"1.2.0-draft.1"}`)
	source := "/**\n * @description Widget\n */\nimport { gone } from \"@vrooli/react-component-library/Missing/1.0.0\";\nexport const Widget = () => gone;\n"
	for _, version := range []string{"1.0.0", "1.1.0", "1.2.0-draft.1"} {
		dir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Widget", "versions", version)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"Widget.tsx": source, "notes.txt": "stray"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

func versionsOfFindings(findings []Finding) []string {
	seen := map[string]bool{}
	for _, finding := range findings {
		if match := versionOfFileRE.FindStringSubmatch(filepath.ToSlash(finding.File)); match != nil {
			seen[match[1]] = true
		}
	}
	versions := make([]string, 0, len(seen))
	for version := range seen {
		versions = append(versions, version)
	}
	sort.Strings(versions)
	return versions
}

// A gate that walks the library for itself must apply the same rule the shared
// source lookups apply: judge the latest release and the open draft, never an
// earlier release. Each gate here reads the library with its own walker, and
// each defect is present in all three versions, so a gate that forgets the rule
// names 1.0.0.
func TestLibraryWalkingGatesJudgeTheLatestReleaseAndDraftNotSupersededOnes(t *testing.T) {
	root := writeSupersededFixture(t)
	for _, gate := range []string{"field-ownership", "version-liveness", "version-shape"} {
		definition, ok := Lookup(gate)
		if !ok {
			t.Fatalf("gate %s is not registered", gate)
		}
		result, err := definition.Run(context.Background(), Scope{Root: root})
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(versionsOfFindings(result.Findings), ",")
		if got != "1.1.0,1.2.0-draft.1" {
			t.Errorf("%s judged versions %q, want the latest release and the draft only", gate, got)
		}
	}
}

// The shared lookup names the latest release and nothing else, whatever the
// package exports map says: it never measures an earlier release in the latest's
// place, and the open draft is reached only by pinning it.
func TestImplementationSourcesAreTheLatestReleaseAndAPinnedVersion(t *testing.T) {
	root := writeSupersededFixture(t)
	sources, err := implementationSources(root, "components.widget")
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].Version != "1.1.0" {
		t.Fatalf("implementation sources %+v, want only the latest release 1.1.0", sources)
	}
	pinned, err := implementationSourcesForScope(root, "components.widget", "1.2.0-draft.1")
	if err != nil || len(pinned) != 1 || pinned[0].Version != "1.2.0-draft.1" {
		t.Fatalf("a pinned draft must stay reachable: %+v %v", pinned, err)
	}
	if missing, err := implementationSourcesForScope(root, "components.widget", "9.9.9"); err != nil || missing != nil {
		t.Fatalf("a version with no directory has no source: %+v %v", missing, err)
	}
}

// An asset that has never been released has only its draft, and that draft is
// what the lookup names; a released asset's draft is never a substitute for it.
func TestImplementationSourcesOfAnUnreleasedAssetAreItsDraft(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "components", "Fresh", `{"libraryId":"react-component-library:Fresh","catalogId":"components.fresh","latest":"","draft":"0.1.0-draft.1"}`)
	dir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Fresh", "versions", "0.1.0-draft.1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Fresh.tsx"), []byte("export const Fresh = () => null;"), 0o644); err != nil {
		t.Fatal(err)
	}
	sources, err := implementationSources(root, "components.fresh")
	if err != nil || len(sources) != 1 || sources[0].Version != "0.1.0-draft.1" {
		t.Fatalf("an unreleased asset resolves to its draft: %+v %v", sources, err)
	}
}

// Enumerates every registered gate over the real library and fails when one
// raises a finding on an earlier release, so a gate added later cannot start
// charging immutable history to the asset that has since moved on. The
// exclusion is a declared list, not a skip.
func TestNoGateRaisesFindingsOnSupersededVersions(t *testing.T) {
	if testing.Short() {
		t.Skip("runs every gate over the real library")
	}
	root := liveRoot(t)
	superseded, err := filepath.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", "*", "*", "versions", "*", "*.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	earlier := 0
	for _, path := range superseded {
		if !isAuthoredVersion(path) {
			earlier++
		}
	}
	if earlier == 0 {
		t.Fatal("the library has no earlier release, so this sweep would prove nothing")
	}
	for _, definition := range Definitions() {
		if _, history := releaseHistoryGates[definition.ID]; history {
			continue
		}
		t.Run(definition.ID, func(t *testing.T) {
			t.Parallel()
			result, err := definition.Run(context.Background(), Scope{Root: root})
			if err != nil {
				t.Skipf("gate cannot run over the real library here: %v", err)
			}
			var charged []string
			for _, finding := range result.Findings {
				if versionDir := supersededVersionOf(root, finding.File); versionDir != "" && !releaseHistoryFindings[finding.Code] {
					charged = append(charged, finding.Code+" "+versionDir)
				}
			}
			if len(charged) > 0 {
				sort.Strings(charged)
				t.Errorf("%s judged %d earlier release(s), first %s; scope it with isAuthoredVersion (or implementationSources)", definition.ID, len(charged), charged[0])
			}
		})
	}
}
