package bundle

import (
	"archive/tar"
	"compress/gzip"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/assets"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	bundlemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/telemetry"
)

// watcherFor is every kind of computer a person can choose as a watcher, and
// where Compute Manager looks for the program.
var watcherFor = map[string]string{
	"windows/amd64": "watchers/windows-amd64/vrooli-compute-watcher.exe",
	"darwin/amd64":  "watchers/darwin-amd64/vrooli-compute-watcher",
	"darwin/arm64":  "watchers/darwin-arm64/vrooli-compute-watcher",
	"linux/amd64":   "watchers/linux-amd64/vrooli-compute-watcher",
	"linux/arm64":   "watchers/linux-arm64/vrooli-compute-watcher",
}

// packageApp packages services as an app for Linux only. compile may be nil
// for the real compiler.
func packageApp(t *testing.T, app string, m bundlemanifest.Manifest, compile ServiceCompiler) (string, error) {
	t.Helper()
	m.SchemaVersion, m.Target = "v1", "desktop"
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(app, "bundle.json")
	if err := os.WriteFile(manifestPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	options := []PackagerOption{WithRuntimeResolver(packagerRuntimeResolver{dir: app}), WithRuntimeBuilder(packagerRuntimeBuilder{}), WithCLIStager(&packagerCLIStager{}), WithSizeCalculator(packagerSizeCalculator{})}
	if compile != nil {
		options = append(options, WithServiceCompiler(compile))
	}
	result, err := NewPackager(options...).Package(app, manifestPath, "electron", []string{"linux-amd64"})
	if err != nil {
		return "", err
	}
	return result.BundleDir, nil
}

func goAPI(id, source string) bundlemanifest.Service {
	return bundlemanifest.Service{ID: id, Type: "api-binary", Build: &bundlemanifest.BuildConfig{Type: "go", SourceDir: source},
		Binaries: map[string]bundlemanifest.Binary{"linux-amd64": {Path: strings.TrimSuffix(source, "api") + "bin/api/linux-x64/api"}}}
}

// startCheck is what the installed app checks before it starts a service.
func startCheck(t *testing.T, bundleDir, service string) error {
	t.Helper()
	m, err := bundlemanifest.LoadManifest(filepath.Join(bundleDir, "bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(m.Services, func(s bundlemanifest.Service) bool { return s.ID == service })
	return assets.NewVerifier(bundleDir, infra.RealFileSystem{}, telemetry.NopRecorder{}).EnsureAssets(m.Services[i])
}

func TestAPackagedComputeManagerContainsAWatcherForEveryTarget(t *testing.T) {
	// The real source, in a copy, because a build writes beside it.
	source, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	for _, shared := range []string{"go.mod", "go.sum", "packages", "internal"} {
		if err := os.Symlink(filepath.Join(source, shared), filepath.Join(repo, shared)); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(repo, "scenarios", "compute-manager")
	if err := copyDir(filepath.Join(source, "scenarios", "compute-manager", "api"), filepath.Join(app, "api")); err != nil {
		t.Fatal(err)
	}
	m := bundlemanifest.Manifest{App: bundlemanifest.App{Scenario: "compute-manager"}, Services: []bundlemanifest.Service{goAPI("api", "api")}}

	bundleDir, err := packageApp(t, app, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	for target, at := range watcherFor {
		info, err := buildinfo.ReadFile(filepath.Join(bundleDir, at))
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		built := map[string]string{}
		for _, setting := range info.Settings {
			built[setting.Key] = setting.Value
		}
		if info.Path != "compute-manager/cmd/watcher" || built["GOOS"]+"/"+built["GOARCH"] != target {
			t.Errorf("%s holds %s for %s/%s", at, info.Path, built["GOOS"], built["GOARCH"])
		}
	}
	if err := startCheck(t, bundleDir, "api"); err != nil {
		t.Fatalf("the installed app would not start: %v", err)
	}
	if err := os.Remove(filepath.Join(bundleDir, watcherFor["darwin/arm64"])); err != nil {
		t.Fatal(err)
	}
	if startCheck(t, bundleDir, "api") == nil {
		t.Fatal("the installed app starts without one of its watchers")
	}
}

// oneMissing builds everything but the program for one kind of computer.
type oneMissing struct{ target, how string }

func (c oneMissing) Compile(svc bundlemanifest.Service, platform, root string) (string, error) {
	out := filepath.Join(root, "built", svc.ID, platform)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	content := []byte(platform)
	if platform == c.target {
		switch c.how {
		case "fails":
			return "", errors.New("does not compile")
		case "leaves no file":
			return out, nil
		case "leaves an empty file":
			content = nil
		}
	}
	return out, os.WriteFile(out, content, 0o755)
}

func TestAMissingWatcherStopsThePackaging(t *testing.T) {
	m := bundlemanifest.Manifest{App: bundlemanifest.App{Scenario: "compute-manager"}, Services: []bundlemanifest.Service{goAPI("api", "api")}}
	for target := range watcherFor {
		for _, how := range []string{"fails", "leaves no file", "leaves an empty file"} {
			_, err := packageApp(t, t.TempDir(), m, oneMissing{target: strings.ReplaceAll(target, "/", "-"), how: how})
			if err == nil || !strings.Contains(err.Error(), target) {
				t.Errorf("%s %s: %v", target, how, err)
			}
		}
	}
	// Renaming the service that hands the watchers out must not drop them.
	m.Services[0].ID = "server"
	if _, err := packageApp(t, t.TempDir(), m, oneMissing{}); err == nil {
		t.Error("packaged with no service to hand the watchers out")
	}
}

func TestWatchersComeAlongInsideAnotherApp(t *testing.T) {
	repo := t.TempDir()
	app := filepath.Join(repo, "scenarios", "desktop-app")
	source := filepath.Join(repo, "scenarios", "compute-manager", "api")
	for _, dir := range []string{app, source} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := bundlemanifest.Manifest{
		App:      bundlemanifest.App{Scenario: "desktop-app"},
		Peers:    []bundlemanifest.Peer{{Scenario: "compute-manager", BundlePolicy: "embed"}},
		Services: []bundlemanifest.Service{goAPI("api", "api"), goAPI("compute-manager--api", "peers/compute-manager/api")},
	}
	bundleDir, err := packageApp(t, app, m, oneMissing{})
	if err != nil {
		t.Fatal(err)
	}
	for target, at := range watcherFor {
		got, err := os.ReadFile(filepath.Join(bundleDir, "peers", "compute-manager", at))
		if err != nil || string(got) != strings.ReplaceAll(target, "/", "-") {
			t.Errorf("%s: %q, %v", target, got, err)
		}
	}
	if err := startCheck(t, bundleDir, "compute-manager--api"); err != nil {
		t.Fatal(err)
	}
}

// A repeated packaging starts from the manifest of the last one.
func TestPackagingAgainReplacesTheWatchers(t *testing.T) {
	app := t.TempDir()
	m := bundlemanifest.Manifest{App: bundlemanifest.App{Scenario: "compute-manager", Version: "1.2.3"}, Services: []bundlemanifest.Service{goAPI("api", "api")}}
	bundleDir, err := packageApp(t, app, m, oneMissing{})
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(bundleDir, watcherFor["linux/arm64"])
	if err := os.WriteFile(old, []byte("last month's"), 0o755); err != nil {
		t.Fatal(err)
	}
	again, err := bundlemanifest.LoadManifest(filepath.Join(bundleDir, "bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bundleDir, err = packageApp(t, app, *again, oneMissing{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(old); string(got) != "linux-arm64" {
		t.Fatalf("an old watcher stayed: %q", got)
	}
	final, err := bundlemanifest.LoadManifest(filepath.Join(bundleDir, "bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Services[0].Assets) != len(watcherFor) || final.App.Version != "1.2.3" {
		t.Fatalf("manifest after two packagings: %+v", final)
	}
}

func TestWatchersComeAlongWhenComputeManagerIsAddedLater(t *testing.T) {
	api := goAPI("api", "api")
	api.Ports = &bundlemanifest.ServicePorts{Requested: []bundlemanifest.PortRequest{{Name: "api"}}}
	api.Health, api.Readiness = bundlemanifest.HealthCheck{Type: "http", Path: "/health", PortName: "api"}, bundlemanifest.ReadinessCheck{Type: "health_success", PortName: "api"}
	m := bundlemanifest.Manifest{App: bundlemanifest.App{Scenario: "compute-manager", Version: "1.2.3"}, Services: []bundlemanifest.Service{api}}
	bundleDir, err := packageApp(t, t.TempDir(), m, oneMissing{})
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "compute-manager.tar.gz")
	if _, err := PackageComponent(bundleDir, archive, component.Entry{
		SchemaVersion: 1, ID: "compute-manager", Owner: "compute-manager", Version: "1.2.3", OS: "linux", Arch: "amd64", HostRange: ">=0.0.1 <1.0.0",
		StateClass: "stateless", License: "Vrooli source license", ArtifactURL: "http://127.0.0.1:1/api/v1/components?id=compute-manager",
		Provides: []component.Feature{{ID: "compute.rent", Service: "api", Port: "api"}},
	}); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var inside []string
	for files := tar.NewReader(unzipped); ; {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		inside = append(inside, header.Name)
	}
	for _, at := range watcherFor {
		if !slices.Contains(inside, "peers/compute-manager/"+at) {
			t.Errorf("%s is not in the component", at)
		}
	}
}
