package releaseinstall

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

func TestFullSetupSourceMeasuresGoOnce(t *testing.T) {
	for _, tc := range []struct {
		name, mod, want    string
		duplicate, invalid bool
	}{
		{"minimum", "go 1.26.0\n", "go1.26.0", false, false},
		{"suggested", "go 1.21.0\ntoolchain go1.26.0\n", "go1.21.0", false, false},
		{"unspecified", "", "", false, false},
		{"duplicate", "go 1.25.1\n", "", true, true},
		{"invalid", "go one.two\n", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "module github.com/vrooli/vrooli\n" + tc.mod
			archive := filepath.Join(t.TempDir(), SourceAsset)
			entries := []tarFixtureEntry{{name: "Vrooli/go.mod", body: body, mode: 0o644}}
			if tc.duplicate {
				entries = append(entries, entries[0])
			}
			writeSourceArchive(t, archive, entries)
			got, err := measureSourceArchive(archive)
			if (err != nil) != tc.invalid {
				t.Fatalf("got %+v, %v", got, err)
			}
			if !tc.invalid && (got.goMinimum != tc.want || got.expanded != uint64(len(body)) || got.entries != 1) {
				t.Fatalf("got %+v", got)
			}
		})
	}
	if _, err := sourceGoMinimum(strings.NewReader(strings.Repeat(" ", (4<<20)+1))); err == nil {
		t.Fatal("oversized go.mod accepted")
	}
}

func TestFullSetupGoPrerequisite(t *testing.T) {
	for _, tc := range []struct {
		installed string
		blocked   bool
	}{
		{"go1.21.13", true}, {"go1.26rc1", true}, {"go1.26.0", false}, {"go1.27.1", false}, {"unknown", false},
	} {
		if got := goVersionBlocker("go1.26.0", tc.installed); (got != nil) != tc.blocked {
			t.Errorf("%s got %+v", tc.installed, got)
		}
	}
	goPath := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		goPath += ".exe"
	}
	if _, err := os.Stat(goPath); err != nil {
		t.Skip("test toolchain unavailable")
	}
	plan := FullSetupPlan{Dependencies: []FullSetupDependency{{Name: "go", Present: true, Detail: goPath}}}
	if got := fullSetupGoPrerequisite("go1.999.0", plan); got != nil {
		t.Fatalf("files-only was blocked: %+v", got)
	}
	plan.Selection.RunSetup = true
	if got := fullSetupGoPrerequisite("go1.999.0", plan); got == nil || !got.Recoverable || got.Code != "go-toolchain-too-old" {
		t.Fatalf("setup blocker = %+v", got)
	}
	plan.Dependencies[0].Present = false
	if got := fullSetupGoPrerequisite("go1.999.0", plan); got != nil {
		t.Fatalf("missing tool blocked bootstrap: %+v", got)
	}
}

func TestFullSetupToolLookupMatchesInstalledCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses Unix tool locations")
	}
	home, selected := t.TempDir(), t.TempDir()
	managed := filepath.Join(home, "go", "bin")
	if err := os.MkdirAll(managed, 0o700); err != nil {
		t.Fatal(err)
	}
	// An inert file is sufficient for a lookup. Neither tool should be run.
	compiler, plugin := filepath.Join(selected, "go"), filepath.Join(managed, "vrooli-test-plugin")
	for _, path := range []string{compiler, plugin} {
		if err := os.WriteFile(path, nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", selected)
	find := fullSetupToolLookup(home)
	for name, want := range map[string]string{"go": compiler, "vrooli-test-plugin": plugin} {
		path, err := find(name)
		if err != nil || path != want {
			t.Fatalf("reviewed %q = %q, %v, want %q", name, path, err, want)
		}
	}
	if got := os.Getenv("PATH"); got != selected {
		t.Fatalf("review mutated PATH to %q", got)
	}
}

func TestFullSetupSourceToolPinsDuringArchiveMeasurement(t *testing.T) {
	archive := filepath.Join(t.TempDir(), SourceAsset)
	entries := []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\ngo 1.26.0\n", mode: 0o644},
		{name: "Vrooli/internal/tools/go/tool.json", body: `{"name":"go","version":"1.26.0"}`, mode: 0o644},
		{name: "Vrooli/internal/tools/git/tool.json", body: `{"name":"git"}`, mode: 0o644},
		{name: "Vrooli/internal/tools/node/tool.json", body: `{not json`, mode: 0o644},
	}
	writeSourceArchive(t, archive, entries)
	got, err := measureSourceArchive(archive, "go", "git")
	if err != nil {
		t.Fatal(err)
	}
	if got.toolVersions["go"] != "1.26.0" || got.toolVersions["git"] != "" {
		t.Fatalf("versions = %+v", got.toolVersions)
	}
	if _, found := got.toolVersions["node"]; found {
		t.Fatalf("unselected tool manifest was read: %+v", got.toolVersions)
	}

	for name, tc := range map[string]struct {
		entries []tarFixtureEntry
	}{
		"malformed":  {[]tarFixtureEntry{{name: "Vrooli/internal/tools/go/tool.json", body: `{"name":"go"`, mode: 0o644}}},
		"wrong name": {[]tarFixtureEntry{{name: "Vrooli/internal/tools/go/tool.json", body: `{"name":"node","version":"1.0.0"}`, mode: 0o644}}},
		"duplicate": {[]tarFixtureEntry{
			{name: "Vrooli/internal/tools/go/tool.json", body: `{"name":"go","version":"1.26.0"}`, mode: 0o644},
			{name: "Vrooli/internal/tools/go/tool.json", body: `{"name":"go","version":"1.26.0"}`, mode: 0o644},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), SourceAsset)
			writeSourceArchive(t, path, append([]tarFixtureEntry{{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\n", mode: 0o644}}, tc.entries...))
			if _, err := measureSourceArchive(path, "go"); err == nil {
				t.Fatal("invalid tool manifest accepted")
			}
		})
	}
	if _, err := sourceToolVersion(strings.NewReader(strings.Repeat(" ", (1<<20)+1)), "go"); err == nil {
		t.Fatal("oversized tool manifest accepted")
	}
	if safeToolVersion("1.26.0\nforged") != "" || safeToolVersion(" 1.26.0 ") != "1.26.0" {
		t.Fatal("unsafe version display accepted")
	}
}

func TestFullSetupSourceCapturesActualBootstrapPinDeclarations(t *testing.T) {
	tools := []string{"git", "go", "node", "pnpm"}
	entries := []tarFixtureEntry{{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\n", mode: 0o644}}
	want := map[string]string{}
	for _, name := range tools {
		raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "tools", name, "tool.json"))
		if err != nil {
			t.Fatal(err)
		}
		var manifest hostreqkit.ToolManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatal(err)
		}
		want[name] = safeToolVersion(manifest.Version)
		entries = append(entries, tarFixtureEntry{name: "Vrooli/internal/tools/" + name + "/tool.json", body: string(raw), mode: 0o644})
	}
	if want["go"] != "1.26.0" || want["git"] != "" {
		t.Fatalf("actual declarations = %+v", want)
	}
	archive := filepath.Join(t.TempDir(), SourceAsset)
	writeSourceArchive(t, archive, entries)
	got, err := measureSourceArchive(archive, tools...)
	if err != nil {
		t.Fatal(err)
	}
	for name, version := range want {
		if got.toolVersions[name] != version {
			t.Fatalf("%s pin = %q, want %q", name, got.toolVersions[name], version)
		}
	}
}

func TestFullSetupReviewPlanCarriesPinsAndDigestChanges(t *testing.T) {
	p := &preparedFullSetup{
		supported: false,
		profile:   setupcontract.Profile{Name: "development", BootstrapTools: []string{"git", "go", "node", "pnpm"}},
		request:   FullSetupRequest{RunSetup: true},
		files:     map[string]string{}, assetSizes: map[string]uint64{},
		toolVersions: map[string]string{"go": "1.26.0", "pnpm": "10.34.9"},
	}
	plan, err := baseFullSetupPlan(p, func(string) (string, error) { return "", errors.New("missing") })
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"go": "1.26.0", "pnpm": "10.34.9"}
	for _, dep := range plan.Dependencies {
		if dep.Present || dep.RequiredVersion != want[dep.Name] {
			t.Fatalf("dependency = %+v", dep)
		}
	}
	changed := plan
	changed.Dependencies = append([]FullSetupDependency(nil), plan.Dependencies...)
	for i := range changed.Dependencies {
		if changed.Dependencies[i].Name == "go" {
			changed.Dependencies[i].RequiredVersion = "1.26.1"
		}
	}
	initialDigest, err := fullSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	changedDigest, err := fullSetupPlanDigest(changed)
	if err != nil {
		t.Fatal(err)
	}
	if initialDigest == changedDigest {
		t.Fatal("full setup review digest ignored the exact tool pin")
	}
	transition := FullSetupTransitionPlan{Dependencies: plan.Dependencies}
	transitionChanged := transition
	transitionChanged.Dependencies = changed.Dependencies
	transitionDigest, err := fullSetupTransitionDigest(transition)
	if err != nil {
		t.Fatal(err)
	}
	transitionChangedDigest, err := fullSetupTransitionDigest(transitionChanged)
	if err != nil {
		t.Fatal(err)
	}
	if transitionDigest == transitionChangedDigest {
		t.Fatal("upgrade review digest ignored the exact tool pin")
	}
	home := t.TempDir()
	supported := &preparedFullSetup{
		supported:      true,
		profile:        p.profile,
		target:         publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH},
		release:        FullSetupRelease{Version: "v1.2.3"},
		request:        FullSetupRequest{RunSetup: true},
		home:           home,
		installDir:     filepath.Join(home, "bin"),
		sourceRoot:     filepath.Join(home, "src"),
		files:          map[string]string{},
		assetSizes:     map[string]uint64{SourceAsset: 1},
		sourceExpanded: 1, sourceEntries: 1,
		toolVersions: map[string]string{"go": "1.26.0"},
	}
	withSetup, err := baseFullSetupPlan(supported, nil)
	if err != nil {
		t.Fatal(err)
	}
	supported.request.RunSetup = false
	supported.request.Source.ID = "second"
	withoutSetup, err := baseFullSetupPlan(supported, nil)
	if err != nil {
		t.Fatal(err)
	}
	mentionsSeparateTools := func(plan FullSetupPlan) bool {
		for _, unknown := range plan.Footprint.Unknowns {
			if unknown.Item == "separate tool installation" && strings.Contains(unknown.Why, "extra disk space") {
				return true
			}
		}
		return false
	}
	if !mentionsSeparateTools(withSetup) || mentionsSeparateTools(withoutSetup) {
		t.Fatalf("separate tool unknowns with = %+v, without = %+v", withSetup.Footprint.Unknowns, withoutSetup.Footprint.Unknowns)
	}
}
