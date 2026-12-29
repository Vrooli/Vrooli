package lifecycle

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/vrooli/api-core/staleness"
	"github.com/vrooli/api-core/storage/storagetest"
	repocontract "github.com/vrooli/repo-contract-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/buildinfo"
	nodert "github.com/vrooli/vrooli/internal/nodejsruntime"
	"github.com/vrooli/vrooli/internal/scenario"
)

func packagedApp(t *testing.T, marker string) scenario.Scenario {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, filepath.FromSlash(repocontract.AppPackageMarker))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	return scenario.Scenario{Slug: "tide-notes", Path: dir, Packaged: true}
}

func TestAPackageHasTheIdentityOfItsRelease(t *testing.T) {
	first, err := scenarioBuildIdentity(packagedApp(t, `{"version":"1.0.0","content_sha256":"a"}`))
	if err != nil {
		t.Fatal(err)
	}
	same, err := scenarioBuildIdentity(packagedApp(t, `{"version":"1.0.0","content_sha256":"a"}`))
	if err != nil || same != first {
		t.Fatalf("one release has two identities: %s and %s (%v)", first, same, err)
	}
	other, err := scenarioBuildIdentity(packagedApp(t, `{"version":"1.0.0","content_sha256":"b"}`))
	if err != nil || other == first {
		t.Fatalf("two releases with one version number look the same: %v", err)
	}
	broken := packagedApp(t, "{}")
	if err := os.Remove(filepath.Join(broken.Path, filepath.FromSlash(repocontract.AppPackageMarker))); err != nil {
		t.Fatal(err)
	}
	if _, err := scenarioBuildIdentity(broken); err == nil {
		t.Fatal("a package without its marker has an identity")
	}
}

func TestOnlyPackagesAndReleasesStartWithoutBuilding(t *testing.T) {
	t.Setenv(buildinfo.ArtifactModeEnvVar, "")
	source := scenario.Scenario{Slug: "tide-notes", Path: t.TempDir()}
	if carriesBuilds(source) || !carriesBuilds(packagedApp(t, "{}")) {
		t.Fatal("only a package carries its builds in a source checkout")
	}
	t.Setenv(buildinfo.ArtifactModeEnvVar, "1")
	if !carriesBuilds(source) {
		t.Fatal("an app of a release installation would be built from source")
	}
}

func TestAPackagedAppIsToldNotToRebuildItself(t *testing.T) {
	given := map[string]string{"API_PORT": "15000"}
	got := packagedRunEnvironment(given)
	if got[staleness.SkipEnvVar] != "true" || got["API_PORT"] != "15000" {
		t.Fatalf("environment %v", got)
	}
	if _, changed := given[staleness.SkipEnvVar]; changed {
		t.Fatal("the caller's environment was changed")
	}
}

// The computer that an app came to may have no Node, or one of its own that
// nobody tried the app with.
func TestWhatCameBuiltRunsWithVroolisOwnNode(t *testing.T) {
	pinned, err := nodert.PinnedVersion()
	if err != nil {
		t.Fatal(err)
	}
	program := scenario.Component{Run: scenario.ComponentRun{Argv: []string{"{{bin.api}}"}}}
	screens := scenario.Component{Run: scenario.ComponentRun{Argv: []string{"node", "server.js"}}}
	for _, test := range []struct {
		name          string
		parts         map[string]scenario.Component
		names         string
		source        bool
		vrooliRelease string
		want          string
	}{
		{name: "a package with screens", parts: map[string]scenario.Component{"api": program, "ui": screens}, want: pinned},
		{name: "a package without screens", parts: map[string]scenario.Component{"api": program}},
		{name: "a package that names its Node", parts: map[string]scenario.Component{"ui": screens}, names: "22.23.5", want: "22.23.5"},
		{name: "an app of a Vrooli release", parts: map[string]scenario.Component{"ui": screens}, source: true, vrooliRelease: "1", want: pinned},
		{name: "source that somebody works on", parts: map[string]scenario.Component{"ui": screens}, source: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(buildinfo.ArtifactModeEnvVar, test.vrooliRelease)
			app := scenario.Scenario{Slug: "tide-notes", Packaged: !test.source}
			app.Manifest.Components, app.Manifest.Runtime.Node.Version = test.parts, test.names
			if got, err := NodeVersion(app); err != nil || got != test.want {
				t.Fatalf("version %q, %v, want %q", got, err, test.want)
			}
		})
	}
}

// An update that was cut off left the app with data of the release that was
// tried. Every ordinary start goes through this, also one that nobody asked for.
func TestAnAppDoesNotStartBeforeItsDataIsSettled(t *testing.T) {
	if runtime.GOOS == "windows" {
		testkitgo.SkipPlatform(t, "the fixture app copies a file with cp")
	}
	const app = "alpha"
	root, home := t.TempDir(), t.TempDir()
	// The tests of this package keep storage elsewhere. Here it is in the home.
	t.Setenv(storagetest.RootEnv, "")
	seen := filepath.Join(home, "seen")
	notes := filepath.Join(home, ".vrooli", "data", "vrooli", app, "notes")
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{Service: scenario.ServiceMetadata{Name: app},
		Lifecycle: scenario.Lifecycle{Develop: scenario.Phase{Steps: []scenario.PhaseStep{{Name: "look", Exec: []string{"cp", notes, seen}}}}}})
	write := func(text string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Dir(notes), 0o700), os.WriteFile(notes, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	data := appdata.Open(home, filepath.Join(home, ".vrooli", "apps"), app)
	before, err := data.Keep(t.Context(), appdata.Left{Release: "1.0.0-abc"})
	if err != nil {
		t.Fatal(err)
	}
	write("in the form of the one that was tried")
	if err := data.WriteTry(appdata.Try{Release: "2.0.0-abc", Started: true, Before: before.ID()}); err != nil {
		t.Fatal(err)
	}
	runner := newA38LifecycleRunner(t, root, home)

	// While the update is still being worked on, the app does not start at all.
	unlock, err := data.Lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.StartContext(t.Context(), app, StartOptions{}); !errors.Is(err, appdata.ErrBusy) {
		t.Errorf("start during an update: %v", err)
	}
	if _, err := os.Stat(seen); !os.IsNotExist(err) {
		t.Error("the app ran while its data was being changed")
	}
	unlock()

	if _, err := runner.StartContext(t.Context(), app, StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(seen); err != nil || string(got) != "first" {
		t.Errorf("the app started with %q, %v", got, err)
	}
}
